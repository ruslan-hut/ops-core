package responsibility

import (
	"bytes"
	"encoding/csv"
	"strings"
)

// csvGrid parses CSV bytes into a cell grid. UTF-8 BOM is stripped;
// delimiter is sniffed (Google Sheets exports comma, Excel-on-Windows
// locales often semicolon); ragged rows are fine (FieldsPerRecord: -1).
func csvGrid(data []byte) ([][]string, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = sniffDelimiter(data)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	rows, err := r.ReadAll()
	if err != nil {
		return nil, ErrUnsupportedFormat
	}
	if len(rows) == 0 {
		return nil, ErrEmptyFile
	}
	return rows, nil
}

// sniffDelimiter counts candidate separators on the first line, outside
// quoted regions. Comma wins ties — it's what Google Sheets emits.
func sniffDelimiter(data []byte) rune {
	line := string(data)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	commas, semis := 0, 0
	inQuotes := false
	for _, ch := range line {
		switch ch {
		case '"':
			inQuotes = !inQuotes
		case ',':
			if !inQuotes {
				commas++
			}
		case ';':
			if !inQuotes {
				semis++
			}
		}
	}
	if semis > commas {
		return ';'
	}
	return ','
}
