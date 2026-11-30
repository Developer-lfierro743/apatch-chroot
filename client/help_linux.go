package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

//go:generate python3 gen_help.py
//go:embed help.json
var helpJSON []byte

var help = loadHelp()

type helpPage struct {
	Usage, Summary    string
	Aliases, Examples []string
	Options           [][2]string
}

func loadHelp() (catalog struct {
	Front, Page2 [][]string
	FrontNotes   []string `json:"front_notes"`
	Page2Notes   []string `json:"page2_notes"`
	Pages        map[string]helpPage
}) {
	if err := json.Unmarshal(helpJSON, &catalog); err != nil {
		panic(err) // checked-in help data; tests verify the embedded catalog
	}
	return catalog
}

type helpWriter struct {
	io.Writer
	width int
	color bool
}

func (w helpWriter) line(format string, v ...any) { fmt.Fprintf(w, format+"\n", v...) }

func (w helpWriter) style(code, s string) string {
	if !w.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (w helpWriter) lines(s string, indent int) {
	width := max(4, w.width-indent)
	for _, line := range wrap(s, width) {
		w.line("%s%s", strings.Repeat(" ", indent), line)
	}
}

// Keep words and flags intact, even if one is wider than the column.
func wrap(s string, width int) []string {
	lines := []string{}
	line := ""
	for _, word := range strings.Fields(s) {
		if line == "" {
			line = word
		} else if utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) <= width {
			line += " " + word
		} else {
			lines = append(lines, line)
			line = word
		}
	}
	return append(lines, line)
}

func (a cli) showHelp(args []string) bool {
	width := a.width
	if width <= 0 {
		width = 72
	}
	w := helpWriter{a.err, max(32, min(92, width)), a.color}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		if len(args) > 1 {
			if p, ok := help.Pages[helpKey(args[1])]; ok {
				w.page(helpKey(args[1]), p)
				return true
			}
			for _, arg := range args[1:] {
				if arg == "2" {
					w.front(help.Page2, help.Page2Notes)
					return true
				}
			}
		}
		w.front(help.Front, help.FrontNotes)
		return true
	}
	if p, ok := help.Pages[helpKey(args[0])]; ok {
		for _, arg := range args[1:] {
			if arg == "--" {
				break // guest --help belongs to the guest command
			}
			if arg == "-h" || arg == "--help" {
				w.page(helpKey(args[0]), p)
				return true
			}
		}
	}
	return false
}

func helpKey(cmd string) string {
	if cmd == "update" {
		return "check-update"
	}
	return cmd
}

func (w helpWriter) divider() { w.line("%s", w.style("36", strings.Repeat("─", w.width))) }

func (w helpWriter) page(name string, p helpPage) {
	title := name
	if len(p.Aliases) > 0 {
		title += " (" + strings.Join(p.Aliases, ", ") + ")"
	}
	w.line("%s", w.style("1;36", title))
	w.divider()
	w.line("%s %s\n", w.style("2", "Usage:"), w.style("1", valueOr(p.Usage, name)))
	if p.Summary != "" {
		for _, para := range strings.Split(p.Summary, "\n\n") {
			w.lines(para, 0)
			w.line("")
		}
	}
	if len(p.Options) > 0 {
		w.line("%s", w.style("1", "Options:"))
		longest := 0
		for _, option := range p.Options {
			longest = max(longest, utf8.RuneCountInString(option[0]))
		}
		for _, option := range p.Options {
			if w.width < 60 || float64(longest+4) > float64(w.width)*0.6 {
				w.line("  %s", w.style("32", option[0]))
				w.lines(option[1], 6)
				continue
			}
			lines := wrap(option[1], w.width-longest-6)
			w.line("  %s  %s", w.style("32", fmt.Sprintf("%-*s", longest, option[0])), lines[0])
			for _, line := range lines[1:] {
				w.line("%s%s", strings.Repeat(" ", longest+4), line)
			}
		}
		w.line("")
	}
	if len(p.Examples) > 0 {
		w.line("%s", w.style("1", "Examples:"))
		for _, example := range p.Examples {
			w.line("  %s %s", w.style("33", "$"), example)
		}
		w.line("")
	}
}

func (w helpWriter) front(entries [][]string, notes []string) {
	w.line("%s %s", w.style("1;36", program), w.style("2", version))
	w.divider()
	w.lines("A chroot container tool for Android. Runs a privileged daemon via APatch so chroot and mounts work outside Android's app seccomp filter.", 0)
	w.line("\n%s", w.style("1", "Commands:"))
	longest := 0
	for _, entry := range entries {
		longest = max(longest, len(entry[0]))
	}
	for _, entry := range entries {
		var warning string
		color := "32"
		if len(entry) > 2 {
			warning = entry[2]
			if strings.HasPrefix(warning, "!") {
				color = "31"
				warning = strings.TrimSpace(warning[1:])
			}
		}
		w.line("  %s", w.style(color, fmt.Sprintf("%-*s", longest, entry[0])))
		w.lines(entry[1], longest+4)
		if warning != "" {
			for _, line := range wrap("("+warning+")", w.width-longest-8) {
				w.line("%s%s", strings.Repeat(" ", longest+6), w.style("33", line))
			}
		}
	}
	w.line("")
	if len(notes) > 0 {
		w.line("%s", w.style("1", "Notes:"))
		for _, note := range notes {
			for _, line := range wrap(note, w.width-4) {
				w.line("  %s %s", w.style("2", "▸"), line)
			}
		}
		w.line("")
	}
	w.line("%s", w.style("2", "Run '"+program+" <command> --help' for details on a command."))
}
