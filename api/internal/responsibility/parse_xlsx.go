package responsibility

import (
	"bytes"
	"strings"

	"github.com/xuri/excelize/v2"
)

// cellLinks maps 0-based grid coordinates onto the hyperlink attached to the
// cell. Sheets exported from Google attach the URL to the cell while the text
// stays a human title ("Форма Заявки…"), so reading text alone loses the
// link.
type cellLinks map[[2]int]string

func (l cellLinks) at(row, col int) string {
	if l == nil {
		return ""
	}
	return l[[2]int{row, col}]
}

// xlsxGrid parses an XLSX workbook's first sheet into a cell grid plus the
// per-cell hyperlink targets.
func xlsxGrid(data []byte) ([][]string, cellLinks, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, nil, ErrUnsupportedFormat
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, nil, ErrEmptyFile
	}
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		return nil, nil, ErrUnsupportedFormat
	}
	if len(rows) == 0 {
		return nil, nil, ErrEmptyFile
	}
	links := make(cellLinks)
	for ri, row := range rows {
		for ci, cell := range row {
			if strings.TrimSpace(cell) == "" {
				continue
			}
			axis, err := excelize.CoordinatesToCellName(ci+1, ri+1)
			if err != nil {
				continue
			}
			// Internal links (location within the workbook) come back as bare
			// "gid=…" fragments — useless outside the file, so keep URLs only.
			if ok, target, _ := f.GetCellHyperLink(sheets[0], axis); ok && isHTTPURL(target) {
				links[[2]int{ri, ci}] = target
			}
		}
	}
	return rows, links, nil
}

func isHTTPURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}
