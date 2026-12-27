package timereport

import (
	"bytes"
	"fmt"
	"math"
	"time"

	"github.com/xuri/excelize/v2"
)

// ColKind says how a column's values are written, so a figure lands as a
// number and a day as a date — not as text Excel can't sum or sort.
type ColKind int

const (
	ColText ColKind = iota
	ColInt
	ColHours
	ColDate
)

// Col is one column of a sheet.
type Col struct {
	Header string
	Kind   ColKind
	Width  float64
}

// Sheet is one list as a workbook: a title line, the header, the rows and a
// total line. Each row holds one value per column: string, int, float64
// (hours) or time.Time (a day). Total holds the same, nil for blank cells.
type Sheet struct {
	Name  string
	Title string
	Cols  []Col
	Rows  [][]any
	Total []any
}

const (
	titleRow  = 1
	headerRow = 3
)

// workbook writes the sheet as an .xlsx.
func workbook(s Sheet) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	name := s.Name
	if err := f.SetSheetName("Sheet1", name); err != nil {
		return nil, err
	}

	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	title, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 13}})
	if err != nil {
		return nil, err
	}
	dateFmt := "dd.mm.yyyy"
	date, err := f.NewStyle(&excelize.Style{CustomNumFmt: &dateFmt})
	if err != nil {
		return nil, err
	}
	hoursFmt := "0.00"
	hours, err := f.NewStyle(&excelize.Style{CustomNumFmt: &hoursFmt})
	if err != nil {
		return nil, err
	}
	hoursBold, err := f.NewStyle(&excelize.Style{CustomNumFmt: &hoursFmt, Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}

	cell := func(col, row int) string {
		c, _ := excelize.CoordinatesToCellName(col, row)
		return c
	}

	if err := f.SetCellStr(name, cell(1, titleRow), s.Title); err != nil {
		return nil, err
	}
	if err := f.SetCellStyle(name, cell(1, titleRow), cell(1, titleRow), title); err != nil {
		return nil, err
	}
	for i, c := range s.Cols {
		if err := f.SetCellStr(name, cell(i+1, headerRow), c.Header); err != nil {
			return nil, err
		}
		col, _ := excelize.ColumnNumberToName(i + 1)
		w := c.Width
		if w == 0 {
			w = 14
		}
		if err := f.SetColWidth(name, col, col, w); err != nil {
			return nil, err
		}
	}
	last := len(s.Cols)
	if err := f.SetCellStyle(name, cell(1, headerRow), cell(last, headerRow), bold); err != nil {
		return nil, err
	}

	write := func(row int, vals []any, total bool) error {
		for i, c := range s.Cols {
			if i >= len(vals) || vals[i] == nil {
				continue
			}
			at := cell(i+1, row)
			if err := f.SetCellValue(name, at, vals[i]); err != nil {
				return err
			}
			style := 0
			_, isText := vals[i].(string)
			switch {
			case total && isText:
				style = bold
			case c.Kind == ColDate:
				style = date
			case c.Kind == ColHours && total:
				style = hoursBold
			case c.Kind == ColHours:
				style = hours
			case total:
				style = bold
			}
			if style != 0 {
				if err := f.SetCellStyle(name, at, at, style); err != nil {
					return err
				}
			}
		}
		return nil
	}
	row := headerRow + 1
	for _, vals := range s.Rows {
		if err := write(row, vals, false); err != nil {
			return nil, err
		}
		row++
	}
	if len(s.Rows) > 0 {
		if err := f.AutoFilter(name, fmt.Sprintf("%s:%s", cell(1, headerRow), cell(last, row-1)), nil); err != nil {
			return nil, err
		}
	}
	if s.Total != nil {
		if err := write(row, s.Total, true); err != nil {
			return nil, err
		}
	}
	if err := f.SetPanes(name, &excelize.Panes{
		Freeze: true, YSplit: headerRow, TopLeftCell: cell(1, headerRow+1), ActivePane: "bottomLeft",
	}); err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// hours is minutes as hours, to the hundredth.
func hours(minutes int) float64 {
	return math.Round(float64(minutes)/60*100) / 100
}

// excelDay is a report day as a date cell: the calendar day itself, with no
// time zone left for Excel to shift.
func excelDay(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
}
