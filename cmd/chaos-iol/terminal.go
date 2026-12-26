package main

import (
	"os"
	"strings"

	"github.com/tizianno/chaos-iol/internal/report"
)

// terminalOptions decides how the terminal report is drawn, from the terminal
// and the environment. The report package reads neither, so this is the only
// place that does.
//
// Color is on only when the output is a terminal, TERM is not "dumb", NO_COLOR
// is not set to a value (no-color.org: an empty value does not count), and the
// user did not pass --no-color. The bars use ASCII when the user passes --ascii,
// when TERM is "dumb", or when the locale is not UTF-8.
func terminalOptions(isTTY bool, getenv func(string) string, noColor, ascii bool) report.TerminalOptions {
	dumb := getenv("TERM") == "dumb"
	return report.TerminalOptions{
		Color: isTTY && !dumb && getenv("NO_COLOR") == "" && !noColor,
		ASCII: ascii || dumb || !utf8Locale(getenv),
	}
}

// utf8Locale reports whether the locale uses UTF-8. In the POSIX order, LC_ALL
// overrides LC_CTYPE, which overrides LANG, and the first one that is not empty
// decides. With none of them set the answer is no, so the report stays readable
// on a terminal that was not configured for UTF-8.
func utf8Locale(getenv func(string) string) bool {
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := strings.ToLower(getenv(name)); v != "" {
			return strings.Contains(v, "utf-8") || strings.Contains(v, "utf8")
		}
	}
	return false
}

// isTerminal reports whether f is a character device, which is what a terminal
// is. It needs no dependency, but /dev/null is a character device too, so color
// codes sent there are harmless and ignored.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
