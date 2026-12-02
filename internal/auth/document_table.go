package auth

import "encoding/json"

const (
	maxTableAxis  = 512
	maxTableSlots = 65536
)

func validTableCellAttributes(cell documentNode) bool {
	for key, value := range cell.Attrs {
		switch key {
		case "colspan", "rowspan":
			if !validAttributeInteger(value, 1, maxTableAxis) {
				return false
			}
		case "colwidth":
			if value == nil {
				continue
			}
			widths, ok := value.([]any)
			if !ok || len(widths) != cellSpan(cell, "colspan") {
				return false
			}
			for _, width := range widths {
				if !validAttributeInteger(width, 0, 8192) {
					return false
				}
			}
		case "align":
			if value != nil && value != "left" && value != "center" && value != "right" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func cellSpan(cell documentNode, name string) int {
	if number, ok := cell.Attrs[name].(json.Number); ok {
		span, _ := number.Int64()
		return int(span)
	}
	return 1
}

func validTableGrid(table documentNode) bool {
	height := len(table.Content)
	if height > maxTableAxis {
		return false
	}
	width := 0
	for _, cell := range table.Content[0].Content {
		width += cellSpan(cell, "colspan")
	}
	if width == 0 || width > maxTableAxis || width*height > maxTableSlots {
		return false
	}
	// Each column records the first row that can use it again after a row span.
	occupiedUntil := make([]int, width)
	for rowIndex, row := range table.Content {
		column := 0
		for _, cell := range row.Content {
			for column < width && occupiedUntil[column] > rowIndex {
				column++
			}
			end := column + cellSpan(cell, "colspan")
			until := rowIndex + cellSpan(cell, "rowspan")
			if end > width || until > height {
				return false
			}
			for ; column < end; column++ {
				if occupiedUntil[column] > rowIndex {
					return false
				}
				occupiedUntil[column] = until
			}
		}
		for _, until := range occupiedUntil {
			if until <= rowIndex {
				return false
			}
		}
	}
	return true
}
