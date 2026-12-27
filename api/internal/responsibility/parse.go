package responsibility

import (
	"bytes"
	"errors"
	"strings"
	"unicode"
)

// Parse errors map 1:1 onto the import endpoints' stable error codes.
var (
	ErrUnsupportedFormat = errors.New("responsibility: unsupported file format")
	ErrHeaderNotFound    = errors.New("responsibility: header row not found")
	ErrEmptyFile         = errors.New("responsibility: no data rows")
	ErrTooManyRows       = errors.New("responsibility: too many rows")
)

// maxImportRows caps a single import (data rows, counted after empty/junk
// rows are skipped; also the accumulated total of a chunked commit). The
// real sheets are a few hundred rows; twenty thousand is a fat-finger guard,
// not a capacity plan.
const maxImportRows = 20000

// headerScanRows is how deep we look for the header row — real exports
// carry a title or usage-note row or two above it.
const headerScanRows = 10

// MatrixSheetRow is one parsed task line of the responsibility-matrix
// sheet, with merged-cell carry-down already applied. All fields are raw
// sheet text — matching happens later. Process, owner and position cells may
// hold comma-separated lists (see splitList), deduplicated to unique records.
// The subprocess cell is a single name — a task line belongs to exactly one
// subprocess, shared across every process the row lists. Name lists and owner
// lists are independent — an owner cell names who owns the row's process(es),
// not a positional pairing.
type MatrixSheetRow struct {
	Index            int // 0-based data-row index within the file, stable per upload
	ProcessNames     []string
	ProcessOwners    []string
	Subprocess       string
	SubprocessOwners []string
	Task             string
	// Positions are the task's roles, the first the main one (G101). The
	// «Працівник» column is not read: who does a task is the positions'
	// holders in 1C.
	Positions   []string
	Tools       []string
	Regulations []string
	Flowchart   string
}

// SubprocessCell is one subprocess parsed from the catalog sheet's wide
// trailing columns.
type SubprocessCell struct {
	Name  string
	Owner string
}

// CatalogSheetRow is one parsed line of the process-catalog sheet.
type CatalogSheetRow struct {
	Index        int
	Macro        string
	MacroOwner   string
	Process      string
	ProcessOwner string
	Subprocesses []SubprocessCell
}

// sheetGrid turns an uploaded file into a cell grid: XLSX when the payload
// carries the zip magic, CSV otherwise. Extension is ignored — browsers and
// proxies lie about it more often than file contents do. The second return
// carries per-cell hyperlink targets (always empty for CSV — the format has
// nowhere to hide a link).
func sheetGrid(data []byte) ([][]string, cellLinks, error) {
	if len(data) == 0 {
		return nil, nil, ErrEmptyFile
	}
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return xlsxGrid(data)
	}
	grid, err := csvGrid(data)
	return grid, nil, err
}

// findHeader locates the header row: the first of the top rows containing a
// cell that passes want. Returns the row index and the row itself.
func findHeader(grid [][]string, want func(norm string) bool) (int, []string, bool) {
	limit := len(grid)
	if limit > headerScanRows {
		limit = headerScanRows
	}
	for i := 0; i < limit; i++ {
		for _, cell := range grid[i] {
			if want(normName(cell)) {
				return i, grid[i], true
			}
		}
	}
	return 0, nil, false
}

func cellAt(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

// splitList splits a cell that may hold a comma-separated list of names.
// Double-quoted segments keep their embedded commas — the sheets write
// `Типсы, Пробники, "Тестовые зоны, бренд зоны (оффлайн)"` to mean three
// values. Quotes are list-protection syntax and are not part of the name.
// Commas inside parentheses or brackets also don't split — `Работа с
// подрядчиками (условия, поиск, выбор) [маркетинг]` is one name, not three.
// A comma followed by a lowercase continuation doesn't split either: the
// sheets capitalize every real list item, so `Заказы, оплаты и доставка` is
// one name while `Типсы, Пробники` is two (see startsNewItem).
// The result is deduplicated by normalized name ("CMO, CMO, CPO" is two
// values) — repeats in a list cell echo merged rows, never mean two records.
func splitList(cell string) []string {
	cell = strings.TrimSpace(cell)
	if cell == "" {
		return nil
	}
	runes := []rune(cell)
	var out []string
	var b strings.Builder
	inQuote := false
	depth := 0
	for i, r := range runes {
		switch {
		case r == '"':
			inQuote = !inQuote
		case (r == '(' || r == '[') && !inQuote:
			depth++
			b.WriteRune(r)
		case (r == ')' || r == ']') && !inQuote:
			if depth > 0 {
				depth--
			}
			b.WriteRune(r)
		case r == ',' && !inQuote && depth == 0 && startsNewItem(runes[i+1:]):
			if s := strings.TrimSpace(b.String()); s != "" {
				out = append(out, s)
			}
			b.Reset()
		default:
			b.WriteRune(r)
		}
	}
	if s := strings.TrimSpace(b.String()); s != "" {
		out = append(out, s)
	}
	return uniqueByNorm(out)
}

// startsNewItem reports whether the text after a comma opens a new list
// item: an uppercase letter, a digit ("1С"), or a quoted segment. A
// lowercase continuation means the comma belongs to the name. An empty tail
// (trailing comma) splits so the empty segment is dropped as before.
func startsNewItem(rest []rune) bool {
	for _, r := range rest {
		if unicode.IsSpace(r) {
			continue
		}
		return r == '"' || unicode.IsDigit(r) || unicode.IsUpper(r)
	}
	return true
}

// splitLinked handles a link-list cell together with the hyperlink attached
// to the cell. Google Sheets exports keep a human title as the cell text and
// hide the URL in the cell-level hyperlink — text alone loses the link. A
// titled cell collapses into one markdown-style "[title](url)" entry (the UI
// splits it back apart); text that already is a URL keeps the plain
// splitLinks behavior, the attached link being the same URL.
func splitLinked(cell, url string) []string {
	entries := splitLinks(cell)
	if url == "" {
		return entries
	}
	allURLs := len(entries) > 0
	for _, e := range entries {
		if !isHTTPURL(e) {
			allURLs = false
			break
		}
	}
	if allURLs {
		return entries
	}
	title := strings.Join(strings.Fields(cell), " ")
	if title == "" {
		return []string{url}
	}
	return []string{"[" + title + "](" + url + ")"}
}

// uniqueByNorm drops later entries whose normalized name repeats an earlier
// one, keeping order and the first spelling.
func uniqueByNorm(list []string) []string {
	if len(list) < 2 {
		return list
	}
	seen := make(map[string]bool, len(list))
	out := list[:0]
	for _, s := range list {
		k := normName(s)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, s)
	}
	return out
}

// splitLinks turns a link cell into individual entries. Cells hold one URL,
// several URLs separated by newlines, or space-separated URLs pasted on one
// line; free-text tool names ("1С, Notion") stay as a single entry.
func splitLinks(cell string) []string {
	cell = strings.TrimSpace(cell)
	if cell == "" {
		return nil
	}
	var out []string
	for _, line := range strings.Split(cell, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		allURLs := len(fields) > 1
		for _, f := range fields {
			if !strings.HasPrefix(f, "http://") && !strings.HasPrefix(f, "https://") {
				allURLs = false
				break
			}
		}
		if allURLs {
			out = append(out, fields...)
		} else {
			out = append(out, line)
		}
	}
	return out
}

// matrixCols maps the matrix sheet's headers to column indexes; -1 = column
// absent. Resolution is by normalized substring so junk columns, reordering
// and RU/UK header drift don't break the import.
type matrixCols struct {
	process, processOwner, subprocess, subprocessOwner int
	task, position, employee, tools, flowchart         int // employee: located so its header isn't taken for the task column, never read
	regulations                                        []int
}

func resolveMatrixCols(header []string) matrixCols {
	c := matrixCols{
		process: -1, processOwner: -1, subprocess: -1, subprocessOwner: -1,
		task: -1, position: -1, employee: -1, tools: -1, flowchart: -1,
	}
	for i, raw := range header {
		h := normName(raw)
		switch {
		case h == "":
			continue
		case strings.Contains(h, "блок"):
			c.flowchart = pick(c.flowchart, i)
		case strings.Contains(h, "посада"):
			c.position = pick(c.position, i)
		case strings.Contains(h, "працівник") || strings.Contains(h, "работник"):
			c.employee = pick(c.employee, i)
		case strings.Contains(h, "подпроцес") || strings.Contains(h, "підпроцес"):
			if strings.Contains(h, "отв") || strings.Contains(h, "відп") {
				c.subprocessOwner = pick(c.subprocessOwner, i)
			} else {
				c.subprocess = pick(c.subprocess, i)
			}
		case strings.Contains(h, "оунер") || strings.Contains(h, "владелец"):
			c.processOwner = pick(c.processOwner, i)
		case strings.Contains(h, "задач"):
			c.task = pick(c.task, i)
		case strings.Contains(h, "процес"):
			c.process = pick(c.process, i)
		case strings.Contains(h, "інструмент") || strings.Contains(h, "инструмент"):
			c.tools = pick(c.tools, i)
		case strings.Contains(h, "регламент") || strings.Contains(h, "інструкц") ||
			strings.Contains(h, "инструкц") || strings.Contains(h, "політик") ||
			strings.Contains(h, "политик") || strings.Contains(h, "навчан") ||
			strings.Contains(h, "обучен"):
			c.regulations = append(c.regulations, i)
		}
	}
	return c
}

// pick keeps the first hit — trailing junk columns sometimes repeat a header
// word (usage notes, tldv links) and must not displace the real column.
func pick(current, candidate int) int {
	if current != -1 {
		return current
	}
	return candidate
}

// ParseMatrixSheet parses a responsibility-matrix CSV/XLSX export.
func ParseMatrixSheet(data []byte) ([]MatrixSheetRow, error) {
	grid, links, err := sheetGrid(data)
	if err != nil {
		return nil, err
	}
	// The task column header ("Задача") anchors the header row, but owner
	// columns also mention задача ("Відп. за задачу / Посада") — any of
	// them identifies the row equally well.
	headerIdx, header, ok := findHeader(grid, func(h string) bool {
		return strings.Contains(h, "задач")
	})
	if !ok {
		return nil, ErrHeaderNotFound
	}
	cols := resolveMatrixCols(header)
	if cols.task == -1 {
		return nil, ErrHeaderNotFound
	}

	var out []MatrixSheetRow
	var lastProcess, lastProcessOwner, lastSub, lastSubOwner string
	for i := headerIdx + 1; i < len(grid); i++ {
		row := grid[i]
		process := cellAt(row, cols.process)
		processOwner := cellAt(row, cols.processOwner)
		sub := cellAt(row, cols.subprocess)
		subOwner := cellAt(row, cols.subprocessOwner)

		// Merged-cell carry-down: Google Sheets exports blank every cell of
		// a merged region except the first. A new process resets the
		// subprocess carry — the old subprocess belongs to the old process.
		if process == "" {
			process, processOwner = lastProcess, pickText(processOwner, lastProcessOwner)
		} else {
			if normName(process) != normName(lastProcess) {
				lastSub, lastSubOwner = "", ""
			}
			lastProcess, lastProcessOwner = process, processOwner
		}
		if sub == "" {
			sub, subOwner = lastSub, pickText(subOwner, lastSubOwner)
		} else {
			lastSub, lastSubOwner = sub, subOwner
		}

		task := cellAt(row, cols.task)
		if task == "" {
			// Header echoes, spacer rows, the usage-note block — a matrix
			// row without a task carries nothing importable.
			continue
		}
		r := MatrixSheetRow{
			Index:            len(out),
			ProcessNames:     splitList(process),
			ProcessOwners:    splitList(processOwner),
			Subprocess:       sub,
			SubprocessOwners: splitList(subOwner),
			Task:             task,
			Positions:        splitList(cellAt(row, cols.position)),
			Tools:            splitLinked(cellAt(row, cols.tools), links.at(i, cols.tools)),
			Flowchart:        pickText(links.at(i, cols.flowchart), cellAt(row, cols.flowchart)),
		}
		for _, ri := range cols.regulations {
			r.Regulations = append(r.Regulations, splitLinked(cellAt(row, ri), links.at(i, ri))...)
		}
		out = append(out, r)
		// The cap counts data rows, not raw grid rows — XLSX exports carry
		// thousands of styled-but-empty trailing rows that GetRows returns.
		if len(out) > maxImportRows {
			return nil, ErrTooManyRows
		}
	}
	if len(out) == 0 {
		return nil, ErrEmptyFile
	}
	return out, nil
}

func pickText(own, inherited string) string {
	if own != "" {
		return own
	}
	return inherited
}

// catalogCols maps the catalog sheet's fixed left columns.
type catalogCols struct {
	macro, macroOwner, process, processOwner int
	subprocess, subprocessOwner              int
}

func resolveCatalogCols(header []string) catalogCols {
	c := catalogCols{macro: -1, macroOwner: -1, process: -1, processOwner: -1, subprocess: -1, subprocessOwner: -1}
	for i, raw := range header {
		h := normName(raw)
		switch {
		case h == "":
			continue
		case strings.Contains(h, "макро"):
			if strings.Contains(h, "отв") || strings.Contains(h, "відп") {
				c.macroOwner = pick(c.macroOwner, i)
			} else {
				c.macro = pick(c.macro, i)
			}
		case strings.Contains(h, "подпроцес") || strings.Contains(h, "підпроцес"):
			if strings.Contains(h, "отв") || strings.Contains(h, "відп") {
				c.subprocessOwner = pick(c.subprocessOwner, i)
			} else {
				c.subprocess = pick(c.subprocess, i)
			}
		case strings.Contains(h, "оунер") || strings.Contains(h, "владелец"):
			c.processOwner = pick(c.processOwner, i)
		case strings.Contains(h, "процес"):
			c.process = pick(c.process, i)
		}
	}
	return c
}

// ParseCatalogSheet parses a process-catalog CSV/XLSX export. The real
// export is wide and messy: subprocess names spread across an arbitrary run
// of trailing columns, most of them headerless. Every non-empty cell right
// of the process-owner column is treated as a subprocess name, except the
// declared "Отв. Подпроцесса" column, which attaches as the owner of the
// nearest subprocess to its left.
func ParseCatalogSheet(data []byte) ([]CatalogSheetRow, error) {
	grid, _, err := sheetGrid(data)
	if err != nil {
		return nil, err
	}
	headerIdx, header, ok := findHeader(grid, func(h string) bool {
		return strings.Contains(h, "макро")
	})
	if !ok {
		return nil, ErrHeaderNotFound
	}
	cols := resolveCatalogCols(header)
	if cols.macro == -1 {
		return nil, ErrHeaderNotFound
	}

	// Subprocess territory starts at the first declared subprocess column,
	// or right after the last fixed column when none is declared.
	subStart := cols.subprocess
	if subStart == -1 {
		subStart = maxInt(cols.processOwner, maxInt(cols.process, cols.macroOwner)) + 1
	}

	var out []CatalogSheetRow
	var lastMacro, lastMacroOwner string
	for i := headerIdx + 1; i < len(grid); i++ {
		row := grid[i]
		// A row with no content at all is trailing junk, not a merged-cell
		// blank — skip it before the macro carry-down turns it into a
		// phantom data row.
		if rowEmpty(row) {
			continue
		}
		macro := cellAt(row, cols.macro)
		macroOwner := cellAt(row, cols.macroOwner)
		if macro == "" {
			macro, macroOwner = lastMacro, pickText(macroOwner, lastMacroOwner)
		} else {
			lastMacro, lastMacroOwner = macro, macroOwner
		}

		r := CatalogSheetRow{
			Index:        len(out),
			Macro:        macro,
			MacroOwner:   macroOwner,
			Process:      cellAt(row, cols.process),
			ProcessOwner: cellAt(row, cols.processOwner),
		}
		for j := subStart; j < len(row); j++ {
			cell := cellAt(row, j)
			if cell == "" {
				continue
			}
			if j == cols.subprocessOwner {
				if n := len(r.Subprocesses); n > 0 {
					r.Subprocesses[n-1].Owner = cell
				}
				continue
			}
			r.Subprocesses = append(r.Subprocesses, SubprocessCell{Name: cell})
		}
		if r.Macro == "" && r.Process == "" && len(r.Subprocesses) == 0 {
			continue
		}
		out = append(out, r)
		if len(out) > maxImportRows {
			return nil, ErrTooManyRows
		}
	}
	if len(out) == 0 {
		return nil, ErrEmptyFile
	}
	return out, nil
}

// rowEmpty reports whether every cell of the row is blank.
func rowEmpty(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
