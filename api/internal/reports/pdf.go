package reports

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"github.com/ruslan-hut/ops-core/api/internal/reports/fonts"
)

// fontFamily is the arbitrary key we register Montserrat under via
// AddUTF8FontFromBytes — gofpdf uses it to look up the embedded TTF later.
const fontFamily = "Montserrat"

// RenderProtocol writes the meeting protocol PDF to w. Copy is Ukrainian to
// match the team's daily speech (same convention as Telegram + email
// templates). Layout is intentionally plain — section header + flat list +
// blank line — so future iterations can grow tables/columns without painting
// us into a layout corner.
func RenderProtocol(w io.Writer, p Protocol, tz *time.Location) error {
	pdf := fpdf.New("P", "mm", "A4", "")
	if tz == nil {
		tz = time.UTC
	}

	// Register Montserrat (regular + semibold) from embedded bytes.
	pdf.AddUTF8FontFromBytes(fontFamily, "", fonts.Regular)
	pdf.AddUTF8FontFromBytes(fontFamily, "B", fonts.Bold)
	pdf.SetMargins(15, 15, 15)
	pdf.SetAutoPageBreak(true, 18)

	pdf.SetFooterFunc(func() {
		pdf.SetY(-12)
		pdf.SetFont(fontFamily, "", 9)
		pdf.SetTextColor(120, 120, 120)
		pdf.CellFormat(0, 6, fmt.Sprintf("OpsCore — стор. %d", pdf.PageNo()),
			"", 0, "C", false, 0, "")
	})

	pdf.AddPage()
	writeTitle(pdf, p, tz)

	writeTaskBucket(pdf, "Завершено", p.Done, fmtDoneRow(tz))
	writeTaskBucket(pdf, "В роботі", p.InProgress, fmtOpenRow(tz))
	writeTaskBucket(pdf, "Не зроблено", p.NotDone, fmtNotDoneRow(tz))
	writeBlockers(pdf, p.TopBlockers)
	writeTaskBucket(pdf, "Нові задачі", p.NewTasks, fmtNewRow(tz))
	writeEscalations(pdf, p.OpenEscalations, tz)
	writeBPReviews(pdf, p.BPsNeedingRev)

	return pdf.Output(w)
}

func writeTitle(pdf *fpdf.Fpdf, p Protocol, tz *time.Location) {
	pdf.SetTextColor(0, 0, 0)
	pdf.SetFont(fontFamily, "B", 18)
	pdf.CellFormat(0, 10, "Протокол щотижневої зустрічі", "", 1, "L", false, 0, "")
	pdf.SetFont(fontFamily, "", 10)
	pdf.SetTextColor(110, 110, 110)
	pdf.CellFormat(0, 6,
		fmt.Sprintf("Період: %s — %s",
			p.From.In(tz).Format("02.01.2006"),
			p.To.In(tz).Format("02.01.2006")),
		"", 1, "L", false, 0, "")
	pdf.SetTextColor(0, 0, 0)
	pdf.Ln(4)
}

func writeSectionHeader(pdf *fpdf.Fpdf, title string, count int) {
	pdf.SetFont(fontFamily, "B", 13)
	pdf.SetTextColor(0, 0, 0)
	pdf.CellFormat(0, 8, fmt.Sprintf("%s (%d)", title, count), "", 1, "L", false, 0, "")
	// thin rule under the heading for visual rhythm
	pdf.SetDrawColor(220, 220, 220)
	x, y := pdf.GetXY()
	pdf.Line(x, y, x+180, y)
	pdf.Ln(2)
}

func writeTaskBucket(pdf *fpdf.Fpdf, title string, rows []TaskRow, fmtRow func(TaskRow) (string, string)) {
	writeSectionHeader(pdf, title, len(rows))
	if len(rows) == 0 {
		writeEmptyLine(pdf, "—")
		pdf.Ln(3)
		return
	}
	for _, r := range rows {
		head, sub := fmtRow(r)
		writeBullet(pdf, head, sub)
	}
	pdf.Ln(3)
}

func writeBullet(pdf *fpdf.Fpdf, head, sub string) {
	pdf.SetFont(fontFamily, "B", 10)
	pdf.SetTextColor(20, 20, 20)
	pdf.MultiCell(180, 5, "• "+head, "", "L", false)
	if sub != "" {
		pdf.SetFont(fontFamily, "", 9)
		pdf.SetTextColor(110, 110, 110)
		// indent the sub-line under the bullet
		pdf.SetX(pdf.GetX() + 4)
		pdf.MultiCell(176, 4.5, sub, "", "L", false)
	}
	pdf.Ln(1)
}

func writeEmptyLine(pdf *fpdf.Fpdf, txt string) {
	pdf.SetFont(fontFamily, "", 9)
	pdf.SetTextColor(160, 160, 160)
	pdf.CellFormat(0, 5, txt, "", 1, "L", false, 0, "")
}

func writeBlockers(pdf *fpdf.Fpdf, rows []BlockerRow) {
	writeSectionHeader(pdf, "Топ блокерів", len(rows))
	if len(rows) == 0 {
		writeEmptyLine(pdf, "—")
		pdf.Ln(3)
		return
	}
	for _, r := range rows {
		writeBullet(pdf, r.Title, "Заблоковано: "+formatDuration(r.BlockedSeconds))
	}
	pdf.Ln(3)
}

func writeEscalations(pdf *fpdf.Fpdf, rows []EscalationRow, tz *time.Location) {
	writeSectionHeader(pdf, "Відкриті ескалації", len(rows))
	if len(rows) == 0 {
		writeEmptyLine(pdf, "—")
		pdf.Ln(3)
		return
	}
	for _, r := range rows {
		head := fmt.Sprintf("L%d — %s", r.Level, r.TaskTitle)
		sub := fmt.Sprintf("Створено %s", r.CreatedAt.In(tz).Format("02.01.2006"))
		if r.Reason != "" {
			sub += " — " + r.Reason
		}
		writeBullet(pdf, head, sub)
	}
	pdf.Ln(3)
}

func writeBPReviews(pdf *fpdf.Fpdf, rows []BPReviewRow) {
	writeSectionHeader(pdf, "БП на перегляд", len(rows))
	if len(rows) == 0 {
		writeEmptyLine(pdf, "—")
		pdf.Ln(3)
		return
	}
	for _, r := range rows {
		sub := fmt.Sprintf("Прострочено на %d дн.", r.DaysOverdue)
		writeBullet(pdf, r.Title, sub)
	}
	pdf.Ln(3)
}

// fmtDoneRow / fmtOpenRow / etc return (head, sub) for one task row in the
// matching bucket. They close over the timezone so callers don't have to
// thread it through every formatter.
func fmtDoneRow(tz *time.Location) func(TaskRow) (string, string) {
	return func(r TaskRow) (string, string) {
		sub := []string{}
		if r.DoneAt != nil {
			sub = append(sub, "Закрито "+r.DoneAt.In(tz).Format("02.01.2006"))
		}
		if r.Responsible != "" {
			sub = append(sub, r.Responsible)
		}
		return r.Title, strings.Join(sub, " · ")
	}
}

func fmtOpenRow(tz *time.Location) func(TaskRow) (string, string) {
	return func(r TaskRow) (string, string) {
		sub := []string{}
		if r.Deadline != nil {
			sub = append(sub, "Дедлайн "+r.Deadline.In(tz).Format("02.01.2006"))
		}
		if r.Priority != "" {
			sub = append(sub, "Пріоритет "+r.Priority)
		}
		if r.Responsible != "" {
			sub = append(sub, r.Responsible)
		}
		return r.Title, strings.Join(sub, " · ")
	}
}

func fmtNotDoneRow(tz *time.Location) func(TaskRow) (string, string) {
	return func(r TaskRow) (string, string) {
		sub := []string{"Статус: " + r.Status}
		if r.Deadline != nil {
			sub = append(sub, "Дедлайн "+r.Deadline.In(tz).Format("02.01.2006"))
		}
		if r.Responsible != "" {
			sub = append(sub, r.Responsible)
		}
		if r.BlockedReason != "" {
			sub = append(sub, "Причина: "+r.BlockedReason)
		}
		return r.Title, strings.Join(sub, " · ")
	}
}

func fmtNewRow(tz *time.Location) func(TaskRow) (string, string) {
	return func(r TaskRow) (string, string) {
		sub := []string{"Створено " + r.CreatedAt.In(tz).Format("02.01.2006")}
		if r.Responsible != "" {
			sub = append(sub, r.Responsible)
		}
		if r.Priority != "" {
			sub = append(sub, "Пріоритет "+r.Priority)
		}
		return r.Title, strings.Join(sub, " · ")
	}
}

// formatDuration renders blocked seconds as "Xд Yг" — short Ukrainian shape
// that matches the analytics page formatter.
func formatDuration(secs int64) string {
	if secs <= 0 {
		return "0г"
	}
	days := secs / 86400
	hours := (secs % 86400) / 3600
	switch {
	case days > 0 && hours > 0:
		return fmt.Sprintf("%dд %dг", days, hours)
	case days > 0:
		return fmt.Sprintf("%dд", days)
	default:
		return fmt.Sprintf("%dг", hours)
	}
}
