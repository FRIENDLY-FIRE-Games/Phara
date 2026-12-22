package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Responses API image guide: 1,500 images and 512 MB per request.
const (
	openAIImageCount = 1500
	openAIPayloadMax = 512_000_000
	openAIPayloadEnd = "]}]}"
)

type openAIImageOffer struct {
	Number   int `json:"number"`
	Document int `json:"document"`
	Block    int `json:"block"`
	pointer  imagePointer
}

type openAIImageSelection struct {
	offers    []openAIImageOffer
	numbers   []int
	skipFiles string
}

type openAIFile struct {
	number       int
	path         string
	mime         string
	size         int64
	attachmentID int64
}

type openAIPayload struct {
	taskEdit bool
	prefix   []byte
	files    []openAIFile
}

func (file openAIFile) prefix() string {
	if file.attachmentID != 0 {
		label := fmt.Sprintf(`,{"type":"input_text","text":"Attachment ID %d"}`, file.attachmentID)
		if file.mime == "application/pdf" {
			return label + fmt.Sprintf(`,{"type":"input_file","filename":"attachment-%d.pdf","file_data":"data:application/pdf;base64,`, file.attachmentID)
		}
		return label + fmt.Sprintf(`,{"type":"input_image","detail":"auto","image_url":"data:%s;base64,`, file.mime)
	}
	return fmt.Sprintf(`,{"type":"input_text","text":"Image %d"},{"type":"input_image","detail":"auto","image_url":"data:%s;base64,`,
		file.number, file.mime)
}

func (file openAIFile) length() int64 {
	return int64(len(file.prefix())) + ((file.size+2)/3)*4 + 2
}

func (payload openAIPayload) length() int64 {
	result := int64(len(payload.prefix) + len(openAIPayloadEnd))
	for _, file := range payload.files {
		result += file.length()
	}
	return result
}

func (payload openAIPayload) body() io.ReadCloser {
	if len(payload.files) == 0 {
		return io.NopCloser(io.MultiReader(bytes.NewReader(payload.prefix), strings.NewReader(openAIPayloadEnd)))
	}
	reader, writer := io.Pipe()
	go func() { _ = writer.CloseWithError(payload.write(writer)) }()
	return reader
}

func (payload openAIPayload) write(writer io.Writer) error {
	if _, err := writer.Write(payload.prefix); err != nil {
		return err
	}
	for _, file := range payload.files {
		if err := file.write(writer); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, openAIPayloadEnd)
	return err
}

func (file openAIFile) write(writer io.Writer) error {
	handle, err := os.Open(file.path)
	if err != nil {
		return err
	}
	defer handle.Close()
	if _, err := io.WriteString(writer, file.prefix()); err != nil {
		return err
	}
	encoded := base64.NewEncoder(base64.StdEncoding, writer)
	if _, err := io.CopyN(encoded, handle, file.size); err != nil {
		return err
	}
	if err := encoded.Close(); err != nil {
		return err
	}
	_, err = io.WriteString(writer, `"}`)
	return err
}

func openAIImageOffers(claim agentClaim, request agentRequest) ([]openAIImageOffer, error) {
	var offers []openAIImageOffer
	seen := map[imagePointer]bool{}
	collect := func(content documentContent, pointer documentPointer, number int) error {
		var root documentNode
		if decodeMarkdownTree(content.Body, &root) != nil {
			return errDocumentMarkdown
		}
		for i, node := range root.Content {
			var refs documentReferences
			refs.collect(node)
			for _, image := range refs.Images {
				if image.documentPointer != pointer || seen[image] {
					continue
				}
				seen[image] = true
				offers = append(offers, openAIImageOffer{len(offers) + 1, number, i, image})
			}
		}
		return nil
	}
	if err := collect(request.Target, documentPointer{claim.space, claim.document}, 0); err != nil {
		return nil, err
	}
	for i, source := range request.Sources {
		if err := collect(source.Content, documentPointer{source.SpaceID, source.ID}, i+1); err != nil {
			return nil, err
		}
	}
	return offers, nil
}

type openAIImageRow struct {
	ID, MIME string
	Document int64
	Size     int64
}

func appendOpenAIFiles(ctx context.Context, tx pgx.Tx, directory string, payload *openAIPayload, selection openAIImageSelection,
	available []openAIImageOffer, acceptsImages bool, skipped *[]skippedAgentMaterial) error {
	offered := make(map[int]imagePointer, len(selection.offers))
	for _, item := range selection.offers {
		offered[item.Number] = item.pointer
	}
	allowed := make(map[imagePointer]bool, len(available))
	for _, item := range available {
		allowed[item.pointer] = true
	}
	var ids []string
	for _, number := range selection.numbers {
		pointer := offered[number]
		if allowed[pointer] && acceptsImages && selection.skipFiles == "" {
			ids = append(ids, pointer.ID)
		}
	}
	files := make(map[string]openAIImageRow, len(ids))
	if len(ids) != 0 {
		rows, err := tx.Query(ctx, `SELECT img.id,img.content_type,img.document_id,img.size
			FROM phara_document_images img JOIN phara_documents d ON d.id=img.document_id
			JOIN phara_document_version_images v ON v.document_id=d.id AND v.version=d.version AND v.image_id=img.id
			WHERE img.id=ANY($1)`, ids)
		if err != nil {
			return err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[openAIImageRow])
		if err != nil {
			return err
		}
		for _, row := range items {
			files[row.ID] = row
		}
	}
	length := payload.length()
	seen := map[int]bool{}
	for _, number := range selection.numbers {
		if seen[number] {
			continue
		}
		seen[number] = true
		pointer := offered[number]
		row := files[pointer.ID]
		file := openAIFile{number: number, path: filepath.Join(directory, pointer.ID), mime: row.MIME, size: row.Size}
		var reason string
		switch {
		case !allowed[pointer]:
			reason = "image-unavailable"
		case selection.skipFiles != "":
			reason = selection.skipFiles
		case !acceptsImages:
			reason = "image-format"
		case row.Document != pointer.DocumentID || row.Size <= 0 || !imageIDPattern.MatchString(row.ID):
			reason = "image-unavailable"
		case row.MIME != "image/png" && row.MIME != "image/jpeg":
			reason = "image-format"
		case row.Size > openAIPayloadMax || length+file.length() > openAIPayloadMax:
			reason = "image-limit"
		default:
			info, err := os.Stat(file.path)
			if err != nil || !info.Mode().IsRegular() || info.Size() != row.Size {
				reason = "image-unavailable"
			}
		}
		if reason != "" {
			*skipped = append(*skipped, skippedAgentMaterial{ImageNumber: &number, Reason: reason})
			continue
		}
		payload.files = append(payload.files, file)
		length += file.length()
	}
	return nil
}
