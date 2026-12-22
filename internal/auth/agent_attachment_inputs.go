package auth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	agentAttachmentTextLimit   = 64 << 10
	agentAttachmentFileLimit   = 10 << 20
	agentAttachmentBinaryLimit = 20 << 20
)

type agentAttachmentInput struct {
	taskAttachment
	MIME string `json:"mime"`
	Text string `json:"text,omitempty"`
}

// The task dispatch transaction holds the source space policy locks until the request is written.
func (q *agentQueue) readAgentAttachmentInputs(ctx context.Context, tx pgx.Tx, claim agentClaim, actor int64,
	sources []agentAttachmentSpace, modelsBySpace map[int64]string, models []string, acceptsImages bool,
	skipped *[]skippedAgentMaterial) ([]agentAttachmentInput, []openAIFile, error) {
	var inputs []agentAttachmentInput
	var files []openAIFile
	var textSize, binarySize int64
	for _, source := range sources {
		input, file, reason, err := q.readAgentAttachmentInput(ctx, tx, claim, actor, source,
			slices.Contains(models, modelsBySpace[source.SpaceID]), acceptsImages,
			agentAttachmentTextLimit-textSize, agentAttachmentBinaryLimit-binarySize)
		if err != nil {
			return nil, nil, err
		}
		if reason != "" {
			*skipped = append(*skipped, skippedAgentMaterial{AttachmentID: source.ID, Reason: reason})
			continue
		}
		inputs = append(inputs, input)
		textSize += int64(len(input.Text))
		if file.size != 0 {
			files = append(files, file)
			binarySize += file.size
		}
	}
	return inputs, files, nil
}

func (q *agentQueue) readAgentAttachmentInput(ctx context.Context, tx pgx.Tx, claim agentClaim, actor int64,
	source agentAttachmentSpace, allowed, acceptsImages bool, textLimit, binaryLimit int64) (agentAttachmentInput, openAIFile, string, error) {
	var input agentAttachmentInput
	var file openAIFile
	_, err := libraryRole(ctx, tx, actor, source.SpaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return input, file, "attachment-input-unavailable", nil
	}
	if err != nil {
		return input, file, "", err
	}
	item, task, key, err := readAgentAttachment(ctx, tx, source.ID, source.SpaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return input, file, "attachment-input-unavailable", nil
	}
	if err != nil {
		return input, file, "", err
	}
	if !allowed {
		return input, file, "attachment-input-transfer", nil
	}
	input, file, reason := openAgentAttachmentInput(q.images, key, item, acceptsImages, textLimit, binaryLimit)
	if reason != "" {
		return input, file, reason, nil
	}
	err = q.auditAgentTask(ctx, tx, agentClaim{job: claim.job, space: source.SpaceID, task: task}, actor, "task.agent.read")
	return input, file, "", err
}

func openAgentAttachmentInput(directory, key string, item taskAttachment, acceptsImages bool, textLimit, binaryLimit int64) (agentAttachmentInput, openAIFile, string) {
	input := agentAttachmentInput{taskAttachment: item}
	var file openAIFile
	if item.Size > agentAttachmentFileLimit {
		return input, file, "attachment-input-limit"
	}
	handle, _, err := openTaskAttachment(directory, key, item.Size)
	if err != nil {
		return input, file, "attachment-input-unavailable"
	}
	defer handle.Close()
	var header [512]byte
	n, err := io.ReadFull(handle, header[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return input, file, "attachment-input-unavailable"
	}
	mime := http.DetectContentType(header[:n])
	switch mime {
	case "image/png", "image/jpeg", "application/pdf":
		if !acceptsImages {
			return input, file, "attachment-input-model"
		}
		if item.Size > binaryLimit {
			return input, file, "attachment-input-limit"
		}
		if mime != "application/pdf" {
			if _, ok := taskAttachmentImageConfig(io.NewSectionReader(handle, 0, item.Size)); !ok {
				return input, file, "attachment-input-format"
			}
		}
		input.MIME = mime
		file = openAIFile{path: handle.Name(), mime: mime, size: item.Size, attachmentID: item.ID}
	default:
		switch strings.ToLower(filepath.Ext(item.Name)) {
		case ".txt", ".md", ".csv", ".json", ".log":
		default:
			return input, file, "attachment-input-format"
		}
		if item.Size > textLimit {
			return input, file, "attachment-input-limit"
		}
		data, err := io.ReadAll(io.NewSectionReader(handle, 0, item.Size))
		if err != nil || int64(len(data)) != item.Size {
			return input, file, "attachment-input-unavailable"
		}
		if !utf8.Valid(data) || strings.ContainsFunc(string(data), func(r rune) bool {
			return unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n'
		}) {
			return input, file, "attachment-input-format"
		}
		input.MIME, input.Text = "text/plain", string(data)
	}
	return input, file, ""
}
