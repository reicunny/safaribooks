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

type Display struct {
	mu sync.Mutex

	logger  *log.Logger
	logFile *os.File
	logPath string

	out    io.Writer
	errOut io.Writer
	color  bool

	columns int

	outputDir    string
	outputDirSet bool

	hadError    bool
	stateStatus int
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
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	d := &Display{
		logger:      log.New(f, "", 0),
		logFile:     f,
		logPath:     logPath,
		out:         out,
		errOut:      errOut,
		color:       runtime.GOOS != "windows",
		stateStatus: -1,
	}
	d.columns = terminalColumns()
	return d, nil
}

func terminalColumns() int {
	if v := os.Getenv("COLUMNS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	if term.IsTerminal(int(os.Stdout.Fd())) {
		if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
			return w
		}
	}
	return 80
}

func (d *Display) colored(code, text string) string {
	if !d.color {
		return text
	}
	return code + text + shDefault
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
	pad := ""
	if d.columns > 0 {
		pad = strings.Repeat(" ", d.columns)
	}
	fmt.Fprintf(d.out, "\r%s\r%s\n", pad, msg)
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
	d.Errorf(msg)

	d.mu.Lock()
	if d.outputDirSet {
		d.writeOut(d.colored(shYellow, "[+]") +
			" Please delete the output directory '" + d.outputDir + "' and restart the program.")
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

func (d *Display) ResetState() {
	d.mu.Lock()
	d.stateStatus = -1
	d.mu.Unlock()
}

func (d *Display) State(origin, done int) {
	if origin <= 0 {
		return
	}
	progress := done * 100 / origin
	if progress > 100 {
		progress = 100
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stateStatus >= progress {
		return
	}
	d.stateStatus = progress

	width := d.columns - 11
	if width < 1 {
		width = 1
	}
	bar := progress * width / 100
	if bar > width {
		bar = width
	}
	line := "\r    " + d.colored(shBGYellow,
		"["+strings.Repeat("#", bar)+strings.Repeat("-", width-bar)+"]") +
		fmt.Sprintf("%4d%%", progress)
	if progress == 100 {
		line += "\n"
	}
	fmt.Fprint(d.out, line)
}

func (d *Display) Intro() {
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
	d.mu.Lock()
	defer d.mu.Unlock()
	d.logLine("** Welcome to SafariBooks! **")
	d.writeOut(d.colored(shYellow, art) + "\n" + strings.Repeat("~", max(1, d.columns/2)))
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
		label := row[0]
		if d.color {
			label = shYellow + label + shDefault
		}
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
	d.Info(fmt.Sprintf("Done: %s\n\n"+
		"    If you like it, please * this project on GitHub to make it known:\n"+
		"        https://github.com/lorenzodifuccia/safaribooks\n"+
		"    e don't forget to renew your Safari Books Online subscription:\n"+
		"        %s\n\n", epubFile, defaultBaseURL)+
		d.colored(shBGRed, "[!]")+" Bye!!", false)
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
