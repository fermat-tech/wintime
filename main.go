// Command wintime times the execution of a program and prints real, user, and
// system CPU time to stderr — a Windows port of the Unix time(1) command.
//
// # Installation
//
// Download the binary from the latest release:
//
//	https://github.com/fermat-tech/wintime/releases/latest
//
// Or install with Go:
//
//	go install github.com/fermat-tech/wintime@latest
//
// # Usage
//
//	wintime [-f FORMAT] [-p] [--] COMMAND [ARGS...]
//
// With no options the output matches GNU time's default format:
//
//	real    0m1.234s
//	user    0m0.015s
//	sys     0m0.031s
//
// The -f flag accepts a GNU-time-style format string. Supported specifiers:
// %%  literal percent, %C  command and args, %e  real seconds (decimal),
// %E  real time as [H:]M:SS, %U  user seconds, %S  sys seconds,
// %P  CPU percentage.
//
// The -p flag selects POSIX output (decimal seconds, two places).
//
// wintime exits with the same exit code as the timed command.
package main

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/mattn/go-colorable"
	"github.com/mattn/go-isatty"
)

var (
	toolName string
	stderr   = colorable.NewColorableStderr()
	useColor bool
)

func init() {
	stem := filepath.Base(os.Args[0])
	toolName = strings.TrimSuffix(stem, filepath.Ext(stem))
	useColor = isatty.IsTerminal(os.Stderr.Fd()) && os.Getenv("NO_COLOR") == ""
}

const usageBody = `Times the execution of COMMAND and prints real, user, and sys time.

Options:
  -f FORMAT    Output using FORMAT instead of the default. See below.
  -p           Use POSIX output format (real/user/sys in seconds, two decimals).
  -h, --help   Show this help.

Format specifiers:
  %%   A literal percent sign.
  %C   Name and arguments of the command being timed.
  %e   Elapsed real time in seconds (decimal).
  %E   Elapsed real time as [H:]M:SS.
  %U   User CPU time in seconds (decimal).
  %S   System (kernel) CPU time in seconds (decimal).
  %P   Percentage of CPU used: (user+sys)/real * 100, formatted as integer followed by %%.

Default output:
  real    Xm Y.ZZZs
  user    Xm Y.ZZZs
  sys     Xm Y.ZZZs
`

func main() {
	args := os.Args[1:]
	format := ""
	posix := false

	// parse flags (stop at first non-flag or --)
	for len(args) > 0 {
		a := args[0]
		if a == "--" {
			args = args[1:]
			break
		}
		if a == "-h" || a == "--help" {
			fmt.Fprintf(os.Stdout, "Usage: %s [-f FORMAT] [-p] [--] COMMAND [ARGS...]\n\n%s", toolName, usageBody)
			os.Exit(0)
		}
		if a == "-p" {
			posix = true
			args = args[1:]
			continue
		}
		if a == "-f" {
			if len(args) < 2 {
				fatalf("-f requires an argument")
			}
			format = args[1]
			args = args[2:]
			continue
		}
		if strings.HasPrefix(a, "-f") {
			format = a[2:]
			args = args[1:]
			continue
		}
		break
	}

	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "%s: missing command\n", toolName)
		fmt.Fprintf(os.Stderr, "Try '%s --help' for more information.\n", toolName)
		os.Exit(1)
	}

	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	start := time.Now()
	runErr := cmd.Run()
	real := time.Since(start)

	var userTime, sysTime time.Duration
	if cmd.ProcessState != nil {
		userTime = cmd.ProcessState.UserTime()
		sysTime = cmd.ProcessState.SystemTime()
	}

	// Print timing output to stderr, like GNU time.
	switch {
	case format != "":
		out := expandFormat(format, args, real, userTime, sysTime)
		fmt.Fprintln(stderr, out)
	case posix:
		fmt.Fprintf(stderr, "real %s\nuser %s\nsys  %s\n",
			fmtPosix(real), fmtPosix(userTime), fmtPosix(sysTime))
	default:
		printDefault(real, userTime, sysTime)
	}

	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			os.Exit(exitErr.ExitCode())
		}
		fatalf("%v", runErr)
	}
}

// fmtDuration formats a duration as Xm Y.ZZZs, like GNU time's default.
func fmtDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := d.Seconds()
	mins := int(total) / 60
	secs := total - float64(mins*60)
	return fmt.Sprintf("%dm%.3fs", mins, secs)
}

// fmtPosix formats a duration as seconds with two decimal places (POSIX -p).
func fmtPosix(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	return fmt.Sprintf("%.2f", d.Seconds())
}

// fmtHMS formats as [H:]M:SS (no fractional seconds).
func fmtHMS(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d.Seconds())
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func cpuPct(real, user, sys time.Duration) int {
	if real <= 0 {
		return 0
	}
	numCPU := runtime.NumCPU()
	_ = numCPU
	pct := (user.Seconds() + sys.Seconds()) / real.Seconds() * 100.0
	return int(math.Round(pct))
}

func expandFormat(format string, cmdArgs []string, real, user, sys time.Duration) string {
	var b strings.Builder
	runes := []rune(format)
	for i := 0; i < len(runes); i++ {
		if runes[i] != '%' || i+1 >= len(runes) {
			b.WriteRune(runes[i])
			continue
		}
		i++
		switch runes[i] {
		case '%':
			b.WriteByte('%')
		case 'C':
			b.WriteString(strings.Join(cmdArgs, " "))
		case 'e':
			fmt.Fprintf(&b, "%.6f", real.Seconds())
		case 'E':
			b.WriteString(fmtHMS(real))
		case 'U':
			fmt.Fprintf(&b, "%.6f", user.Seconds())
		case 'S':
			fmt.Fprintf(&b, "%.6f", sys.Seconds())
		case 'P':
			fmt.Fprintf(&b, "%d%%", cpuPct(real, user, sys))
		default:
			b.WriteByte('%')
			b.WriteRune(runes[i])
		}
	}
	return b.String()
}

func printDefault(real, user, sys time.Duration) {
	if useColor {
		fmt.Fprintf(stderr, "\n\033[1mreal\033[0m\t%s\n\033[1muser\033[0m\t%s\n\033[1msys\033[0m\t%s\n",
			fmtDuration(real), fmtDuration(user), fmtDuration(sys))
	} else {
		fmt.Fprintf(stderr, "\nreal\t%s\nuser\t%s\nsys\t%s\n",
			fmtDuration(real), fmtDuration(user), fmtDuration(sys))
	}
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, toolName+": "+format+"\n", a...)
	os.Exit(1)
}
