package auth

import (
	"net/url"
	"phara/internal/visualboard"
)

func parseTeamCapturePreview(raw string) (visualboard.TeamTemplatePreviewRequest, bool) {
	var q visualboard.TeamTemplatePreviewRequest
	if len(raw) > 512 {
		return q, false
	}
	v, e := url.ParseQuery(raw)
	if e != nil {
		return q, false
	}
	for k, values := range v {
		if len(values) != 1 || values[0] == "" {
			return q, false
		}
		switch k {
		case "boardId":
			q.BoardID = visualboard.ID(values[0])
		case "frameId":
			q.FrameID = visualboard.ID(values[0])
		case "generation":
			n, ok := boardSnapshotInteger(values[0], 1)
			if !ok {
				return q, false
			}
			q.Generation = n
		case "revision":
			n, ok := boardSnapshotInteger(values[0], 1)
			if !ok {
				return q, false
			}
			q.Revision = n
		case "teamId":
			n, ok := boardSnapshotInteger(values[0], 1)
			if !ok {
				return q, false
			}
			q.TeamID = n
		case "includeText":
			if values[0] != "true" && values[0] != "false" {
				return q, false
			}
			q.IncludeText = values[0] == "true"
		default:
			return q, false
		}
	}
	return q, q.Validate() == nil
}

type boardTeamSaveWire struct {
	BoardID      visualboard.ID `json:"boardId"`
	FrameID      visualboard.ID `json:"frameId"`
	TemplateID   visualboard.ID `json:"templateId"`
	Generation   int64          `json:"generation"`
	Revision     int64          `json:"revision"`
	TeamID       int64          `json:"teamId"`
	Name         string         `json:"name"`
	IncludeText  bool           `json:"includeText"`
	LayoutSHA256 string         `json:"layoutSha256"`
	Confirm      bool           `json:"confirm"`
}

var teamSaveKeys = map[string]bool{"boardId": true, "frameId": true, "templateId": true, "generation": true, "revision": true, "teamId": true, "name": true, "includeText": true, "layoutSha256": true, "confirm": true}
