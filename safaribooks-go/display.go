package main

import (
	"fmt"
	"io"
	"log"
	"math/rand"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

// RequestRecord is the debug snapshot written to the log when a book aborts.
type RequestRecord struct {
	URL     string
	Data    string
	Others  string
	Status  int
	Headers string
	Body    string
}

type progressStatus int

const (
	progressWaiting progressStatus = iota
	progressRunning
	progressDone
	progressFailed
)

type progressPhase struct {
	name   string
	start  int
	weight int
}

// The phase weights give one book one continuous progress bar. Asset counts
// (chapters/stylesheets/images) are shown in the detail text of that bar.
var progressPhases = map[string]progressPhase{
	"chapters": {name: "chapters", start: 0, weight: 45},
	"styles":   {name: "styles", start: 45, weight: 15},
	"images":   {name: "images", start: 60, weight: 35},
	"epub":     {name: "packaging", start: 95, weight: 5},
}

// ProgressSlot is one live bar in the shared console, normally one per book.
type ProgressSlot struct {
	console *Console

	prefix string
	id     string
	label  string

	phase       string
	phaseName   string
	phaseStart  int
	phaseWeight int
	detail      string
	percent     int
	status      progressStatus
	done        int
	total       int

	lastLabel   string
	lastDetail  string
	lastPercent int
	lastStatus  progressStatus

	lastPrintedPhase  string
	lastPrintedStatus progressStatus
}

// Console owns the shared terminal output. It keeps a live region at the
// bottom of the screen: one progress bar per registered book. Messages are
// printed above that region and the bars are redrawn in place.
type Console struct {
	mu sync.Mutex

	out    io.Writer
	errOut io.Writer

	color       bool
	columns     int
	interactive bool

	introDone bool
	slots     []*ProgressSlot
	rendered  int
}

type fdWriter interface {
	Fd() uintptr
}

func newConsole(out, errOut io.Writer) *Console {
	if out == nil {
		out = os.Stdout
	}
	if errOut == nil {
		errOut = os.Stderr
	}
	c := &Console{
		out:     out,
		errOut:  errOut,
		columns: terminalColumnsFor(out),
	}
	// Windows consoles do not consistently understand ANSI cursor movement,
	// so keep the non-interactive fallback there.
	c.interactive = runtime.GOOS != "windows" &&
		os.Getenv("TERM") != "dumb" &&
		isTerminalWriter(out)
	c.color = c.interactive && runtime.GOOS != "windows"
	return c
}

func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(fdWriter)
	return ok && term.IsTerminal(int(f.Fd()))
}

func terminalColumnsFor(w io.Writer) int {
	if v := os.Getenv("COLUMNS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	if f, ok := w.(fdWriter); ok && term.IsTerminal(int(f.Fd())) {
		if width, _, err := term.GetSize(int(f.Fd())); err == nil && width > 0 {
			return width
		}
	}
	return 80
}

func (c *Console) colored(code, text string) string {
	if !c.color {
		return text
	}
	return code + text + shDefault
}

func (c *Console) Intro() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.introDone {
		return
	}
	c.introDone = true

	var art string
	if rand.Intn(2) == 0 {
		art = `
       ____     ___         _
      / __/__ _/ _/__ _____(_)
     _\ \/ _ ` + "`" + `/ _/ _ ` + "`" + `/ __/ /
    /___/\_,_/_/ \_,_/_/ /_/
      / _ )___  ___  / /__ ___
     / _  / _ \/ _ \/  '_/(_-<
    /____/\___/\___/_/\_\/___/
`
	} else {
		art = `
 ██████╗     ██████╗ ██╗  ██╗   ██╗██████╗
██╔═══██╗    ██╔══██╗██║  ╚██╗ ██╔╝╚════██╗
██║   ██║    ██████╔╝██║   ╚████╔╝   ▄███╔╝
██║   ██║    ██╔══██╗██║    ╚██╔╝    ▀▀══╝
╚██████╔╝    ██║  ██║███████╗██║     ██╗
 ╚═════╝     ╚═╝  ╚═╝╚══════╝╚═╝     ╚═╝
`
	}
	c.printLocked(c.colored(shYellow, art) + "\n" + strings.Repeat("~", max(1, c.columns/2)))
}

func (c *Console) Print(msg string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.printLocked(msg)
}

// PrintErr writes a message to stderr without corrupting the live region.
func (c *Console) PrintErr(msg string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clearLiveLocked()
	fmt.Fprint(c.errOut, msg)
	if !strings.HasSuffix(msg, "\n") {
		fmt.Fprint(c.errOut, "\n")
	}
	c.renderLocked()
}

func (c *Console) printLocked(msg string) {
	c.clearLiveLocked()
	fmt.Fprint(c.out, msg)
	if !strings.HasSuffix(msg, "\n") {
		fmt.Fprint(c.out, "\n")
	}
	c.renderLocked()
}

// AddBook registers a progress bar for one book. With multiple books the
// prefix is typically "Book 1/3: ".
func (c *Console) AddBook(prefix, id string) *ProgressSlot {
	c.mu.Lock()
	defer c.mu.Unlock()

	label := id
	if label == "" {
		label = "book"
	}
	if prefix != "" {
		label = prefix + label
	}
	s := &ProgressSlot{
		console:     c,
		prefix:      prefix,
		id:          id,
		label:       label,
		detail:      "waiting",
		status:      progressWaiting,
		lastLabel:   label,
		lastDetail:  "waiting",
		lastPercent: 0,
		lastStatus:  progressWaiting,
	}
	c.slots = append(c.slots, s)
	c.renderLocked()
	return s
}

// Finish leaves the completed bars on screen and moves the cursor below them.
func (c *Console) Finish() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rendered > 0 {
		fmt.Fprint(c.out, "\n")
		c.rendered = 0
	}
}

func (c *Console) clearLiveLocked() {
	if !c.interactive || c.rendered == 0 {
		return
	}
	if c.rendered > 1 {
		fmt.Fprintf(c.out, "\x1b[%dA", c.rendered-1)
	}
	for i := 0; i < c.rendered; i++ {
		fmt.Fprint(c.out, "\r\x1b[2K")
		if i < c.rendered-1 {
			fmt.Fprint(c.out, "\n")
		}
	}
	if c.rendered > 1 {
		fmt.Fprintf(c.out, "\x1b[%dA", c.rendered-1)
	}
	c.rendered = 0
}

func (c *Console) renderLocked() {
	if !c.interactive {
		return
	}
	c.clearLiveLocked()
	if len(c.slots) == 0 {
		return
	}
	lines := make([]string, 0, len(c.slots))
	for _, slot := range c.slots {
		lines = append(lines, c.lineFor(slot))
	}
	fmt.Fprint(c.out, strings.Join(lines, "\n"))
	c.rendered = len(lines)
}

func (c *Console) printProgressLineLocked(s *ProgressSlot) {
	fmt.Fprintln(c.out, c.lineFor(s))
}

func (c *Console) progressChangedLocked(s *ProgressSlot) {
	if c.interactive {
		if s.label == s.lastLabel && s.detail == s.lastDetail &&
			s.percent == s.lastPercent && s.status == s.lastStatus {
			return
		}
		s.lastLabel = s.label
		s.lastDetail = s.detail
		s.lastPercent = s.percent
		s.lastStatus = s.status
		c.renderLocked()
		return
	}

	// Without a terminal, print one line when a phase starts and one when the
	// book finishes. Never print on every asset update.
	switch s.status {
	case progressDone, progressFailed:
		if s.lastPrintedStatus != s.status {
			s.lastPrintedStatus = s.status
			c.printProgressLineLocked(s)
		}
	case progressRunning:
		if s.phase != s.lastPrintedPhase {
			s.lastPrintedPhase = s.phase
			c.printProgressLineLocked(s)
		}
	}
}

func (c *Console) lineFor(s *ProgressSlot) string {
	label := s.label
	if label == "" {
		label = s.id
	}
	if label == "" {
		label = "book"
	}

	percent := s.percent
	detail := s.detail
	if s.status == progressWaiting {
		percent = 0
		if detail == "" {
			detail = "waiting"
		}
	}

	// Fixed label/detail columns keep every bar the same width and stop the
	// bar from jittering as asset counts grow.
	labelWidth := c.columns / 3
	if labelWidth < 16 {
		labelWidth = 16
	}
	if labelWidth > 40 {
		labelWidth = 40
	}
	detailWidth := c.columns - labelWidth - 3 - 5 - 7
	if detailWidth > 18 {
		detailWidth = 18
	}
	if detailWidth < 6 {
		detailWidth = 6
	}
	suffixWidth := 7 + detailWidth
	barWidth := c.columns - labelWidth - 3 - suffixWidth
	if barWidth < 5 {
		barWidth = 5
	}

	label = fitWidth(label, labelWidth)
	detail = fitWidth(detail, detailWidth)
	suffix := fmt.Sprintf(" %3d%%  %s", percent, detail)

	filled := percent * barWidth / 100
	if filled < 0 {
		filled = 0
	}
	if filled > barWidth {
		filled = barWidth
	}
	bar := "[" + strings.Repeat("#", filled) + strings.Repeat("-", barWidth-filled) + "]"
	code := shBGYellow
	if s.status == progressFailed {
		code = shBGRed
	}
	return label + " " + c.colored(code, bar) + suffix
}

// runeWidth approximates terminal cell width. It covers the common East Asian
// wide ranges so long CJK titles cannot wrap a progress line.
func runeWidth(r rune) int {
	switch {
	case r == 0:
		return 0
	case r < 32 || (r >= 0x7f && r < 0xa0):
		return 0
	case r >= 0x1100 && r <= 0x115f,
		r == 0x2329, r == 0x232a,
		r >= 0x2e80 && r <= 0xa4cf && r != 0x303f,
		r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff,
		r >= 0xfe10 && r <= 0xfe19,
		r >= 0xfe30 && r <= 0xfe6f,
		r >= 0xff00 && r <= 0xff60,
		r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1f64f,
		r >= 0x1f900 && r <= 0x1f9ff,
		r >= 0x20000 && r <= 0x3fffd:
		return 2
	default:
		return 1
	}
}

func stringWidth(s string) int {
	width := 0
	for _, r := range s {
		width += runeWidth(r)
	}
	return width
}

func truncateToWidth(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if stringWidth(s) <= max {
		return s
	}
	if max <= 3 {
		return ""
	}
	limit := max - 3
	width := 0
	var b strings.Builder
	for _, r := range s {
		w := runeWidth(r)
		if width+w > limit {
			break
		}
		width += w
		b.WriteRune(r)
	}
	return b.String() + "..."
}

func fitWidth(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = truncateToWidth(s, width)
	if pad := width - stringWidth(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

func clampPercent(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func (s *ProgressSlot) SetTitle(title string) {
	if title == "" {
		return
	}
	c := s.console
	c.mu.Lock()
	defer c.mu.Unlock()

	label := title
	if s.id != "" {
		label += " (" + s.id + ")"
	}
	if s.prefix != "" {
		label = s.prefix + label
	}
	s.label = label
	c.progressChangedLocked(s)
}

// StartPhase selects the next weighted segment of the book's single bar.
// A negative total means the phase is indeterminate (packaging).
func (s *ProgressSlot) StartPhase(name string, total int) {
	c := s.console
	c.mu.Lock()
	defer c.mu.Unlock()

	spec, ok := progressPhases[name]
	if !ok {
		spec = progressPhase{name: name}
	}
	s.phase = name
	s.phaseName = spec.name
	s.phaseStart = spec.start
	s.phaseWeight = spec.weight
	s.total = total
	s.done = 0
	s.status = progressRunning

	switch {
	case total < 0:
		s.percent = spec.start
		s.detail = spec.name + "..."
	case total == 0:
		s.percent = spec.start + spec.weight
		s.detail = spec.name + " 0/0"
	default:
		s.percent = spec.start
		s.detail = fmt.Sprintf("%s 0/%d", spec.name, total)
	}
	s.percent = clampPercent(s.percent)
	c.progressChangedLocked(s)
}

func (s *ProgressSlot) SetProgress(done, total int) {
	c := s.console
	c.mu.Lock()
	defer c.mu.Unlock()

	if s.phase == "" {
		return
	}
	if total <= 0 {
		total = s.total
	}
	if total <= 0 {
		return
	}
	if done < 0 {
		done = 0
	}
	if done > total {
		done = total
	}
	// Concurrent workers can report counts out of order.
	if done < s.done {
		done = s.done
	}
	s.done = done
	s.total = total

	percent := s.phaseStart
	if s.phaseWeight > 0 {
		percent += s.phaseWeight * done / total
	}
	// Keep the bar monotonic even if a caller reports a smaller count.
	if percent < s.percent {
		percent = s.percent
	}
	s.percent = clampPercent(percent)

	name := s.phaseName
	if name == "" {
		name = s.phase
	}
	s.detail = fmt.Sprintf("%s %d/%d", name, done, total)
	s.status = progressRunning
	c.progressChangedLocked(s)
}

func (s *ProgressSlot) Finish(success bool) {
	c := s.console
	c.mu.Lock()
	defer c.mu.Unlock()

	if s.status == progressDone || s.status == progressFailed {
		return
	}
	if success {
		s.status = progressDone
		s.percent = 100
		s.detail = "done"
	} else {
		s.status = progressFailed
		s.detail = "failed"
		if s.percent >= 100 {
			s.percent = 99
		}
	}
	c.progressChangedLocked(s)
}

// Display is the per-book console/log facade. All books share one Console so
// the logo and live progress region are global to the run.
type Display struct {
	mu sync.Mutex

	logger  *log.Logger
	logFile *os.File
	logPath string

	console *Console
	slot    *ProgressSlot

	outputDir    string
	outputDirSet bool

	hadError    bool
	lastRequest *RequestRecord
}

// displayedError marks an error that Display already rendered on the console.
type displayedError struct {
	msg string
}

func (e *displayedError) Error() string { return e.msg }

func isDisplayed(err error) bool {
	_, ok := err.(*displayedError)
	return ok
}

const (
	shDefault  = "\033[0m"
	shYellow   = "\033[33m"
	shBGRed    = "\033[41m"
	shBGYellow = "\033[43m"
)

func newDisplay(logPath string, out, errOut io.Writer) (*Display, error) {
	return newDisplayWithConsole(logPath, out, errOut, newConsole(out, errOut))
}

func newDisplayWithConsole(logPath string, out, errOut io.Writer, console *Console) (*Display, error) {
	if console == nil {
		console = newConsole(out, errOut)
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return &Display{
		logger:  log.New(f, "", 0),
		logFile: f,
		logPath: logPath,
		console: console,
	}, nil
}

func (d *Display) colored(code, text string) string {
	return d.console.colored(code, text)
}

func (d *Display) timestamp() string {
	return time.Now().Format("02/Jan/2006 15:04:05")
}

// logLine writes one line to the UTF-8 log file.
func (d *Display) logLine(msg string) {
	for _, line := range strings.Split(msg, "\n") {
		d.logger.Printf("[%s] %s", d.timestamp(), line)
	}
}

func (d *Display) writeOut(msg string) {
	d.console.Print(msg)
}

func (d *Display) Info(msg string, state bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.logLine(msg)
	marker := d.colored(shYellow, "[*]")
	if state {
		marker = d.colored(shBGYellow, "[-]")
	}
	d.writeOut(marker + " " + msg)
}

func (d *Display) Errorf(msg string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.hadError = true
	d.logLine(msg)
	d.writeOut(d.colored(shBGRed, "[#]") + " " + msg)
}

// Fatal mirrors Display.exit: it renders the error, points at the output
// directory, saves the last request and returns an error for the caller.
func (d *Display) Fatal(msg string) error {
	return d.fatal(msg, false)
}

// FatalKeep is Fatal without the "delete the output directory" advice. It is
// used for transient CDN blocks, where completed files should be resumed.
func (d *Display) FatalKeep(msg string) error {
	return d.fatal(msg, true)
}

func (d *Display) fatal(msg string, keepFiles bool) error {
	d.Errorf(msg)

	d.mu.Lock()
	if d.outputDirSet {
		advice := " Please delete the output directory '" + d.outputDir + "' and restart the program."
		if keepFiles {
			advice = " Downloaded files are kept; rerun after the cooldown to resume."
		}
		d.writeOut(d.colored(shYellow, "[+]") + advice)
	}
	d.writeOut(d.colored(shBGRed, "[!]") + " Aborting...")
	d.saveLastRequestLocked()
	d.mu.Unlock()

	return &displayedError{msg: msg}
}

func (d *Display) SetOutputDir(dir string) {
	d.Info("Output directory:\n    "+dir, false)
	d.mu.Lock()
	d.outputDir = dir
	d.outputDirSet = true
	d.mu.Unlock()
}

func (d *Display) SetLastRequest(rec RequestRecord) {
	d.mu.Lock()
	d.lastRequest = &rec
	d.mu.Unlock()
}

func (d *Display) saveLastRequestLocked() {
	if d.lastRequest == nil {
		return
	}
	rec := d.lastRequest
	d.logLine(fmt.Sprintf("Last request done:\n\tURL: %s\n\tDATA: %s\n\tOTHERS: %s\n\tSTATUS: %d\n\tHEADERS:\n%s\n\tBODY:\n%s",
		rec.URL, rec.Data, rec.Others, rec.Status, rec.Headers, rec.Body))
}

// StartPhase starts a weighted phase in the current book's single bar.
func (d *Display) StartPhase(name string, total int) {
	if d.slot != nil {
		d.slot.StartPhase(name, total)
	}
}

// State updates the current phase; origin is the total asset count.
func (d *Display) State(origin, done int) {
	if d.slot != nil {
		d.slot.SetProgress(done, origin)
	}
}

func (d *Display) SetBookTitle(title string) {
	if d.slot != nil {
		d.slot.SetTitle(title)
	}
}

func (d *Display) FinishProgress(success bool) {
	if d.slot != nil {
		d.slot.Finish(success)
	}
}

func (d *Display) Intro() {
	d.mu.Lock()
	d.logLine("** Welcome to SafariBooks! **")
	d.mu.Unlock()
	d.console.Intro()
}

func (d *Display) BookInfo(info BookInfo) {
	description := descriptionText(info.Description)
	description = strings.ReplaceAll(description, "\r", " ")
	description = strings.ReplaceAll(description, "\n", " ")
	if description == "" {
		description = "n/d"
	}
	runes := []rune(description)
	if len(runes) >= 500 {
		description = string(runes[:500]) + "..."
	}

	authors := joinNames(info.Authors)
	publishers := joinNames(info.Publishers)
	rows := [][2]string{
		{"Title", info.Title},
		{"Authors", authors},
		{"Identifier", info.Identifier},
		{"ISBN", info.ISBN},
		{"Publishers", publishers},
		{"Rights", info.Rights},
		{"Description", description},
		{"Release Date", info.Issued},
		{"URL", info.WebURL},
	}
	for _, row := range rows {
		label := d.colored(shYellow, row[0])
		d.Info(fmt.Sprintf("%s: %s", label, row[1]), true)
	}
}

func joinNames(names []Name) string {
	parts := make([]string, 0, len(names))
	for _, n := range names {
		parts = append(parts, n.Name)
	}
	return strings.Join(parts, ", ")
}

func (d *Display) Done(epubFile string) {
	d.Info("Done: "+epubFile, false)
}

func (d *Display) HadError() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hadError
}

func (d *Display) LogPath() string { return d.logPath }

func (d *Display) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.logFile != nil {
		_ = d.logFile.Close()
		d.logFile = nil
	}
}

// removeLogIfClean deletes the per-book log on a clean run, like the Python
// implementation does unless --preserve-log was passed.
func (d *Display) removeLogIfClean(preserve bool) {
	if preserve || d.HadError() {
		return
	}
	_ = os.Remove(d.logPath)
}
