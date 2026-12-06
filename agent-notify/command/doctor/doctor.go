// Package doctor reports where everything lives and what is wrong with it. It
// opens each thing separately rather than through [internal/core], so that it
// can say which one failed.
package doctor

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/lassoColombo/agent-notify/internal/config"
	"github.com/lassoColombo/agent-notify/internal/containers"
	"github.com/lassoColombo/agent-notify/internal/handshake"
	"github.com/lassoColombo/agent-notify/internal/logs"
	"github.com/lassoColombo/agent-notify/internal/onewatcher"
	"github.com/lassoColombo/agent-notify/internal/onpath"
	"github.com/lassoColombo/agent-notify/internal/paths"
	"github.com/lassoColombo/agent-notify/internal/process"
	"github.com/lassoColombo/agent-notify/internal/sessionstore"
	"github.com/lassoColombo/agent-notify/session"
)

// Command exits non-zero when something is wrong: doctor is run by a person
// who wants to know, unlike the hook path (R2).
func Command() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "where everything lives, and what is wrong with it",
		Long: `Names what it does NOT check as well as what it does, so that its output
never reads as a clean bill of health for something still being built.`,
		Args: cobra.NoArgs,
		Run: func(command *cobra.Command, arguments []string) {
			if code := doctor(); code != 0 {
				os.Exit(code)
			}
		},
	}
}

func doctor() int {
	healthy := true

	layout, err := paths.FromEnvironment()
	if err != nil {
		fmt.Fprintf(os.Stderr, "agent-notify doctor: %v\n", err)
		return 1
	}

	fmt.Printf("agent-notify %s   %s/%s\n\n", session.Version, runtime.GOOS, runtime.GOARCH)

	root := "(default — " + paths.TheVariableThatNamesTheRoot + " is not set)"
	if layout.Root != "" {
		root = layout.Root
	}
	fmt.Println("paths")
	for _, line := range [][2]string{
		{"root", root},
		{"state", layout.State},
		{"runtime", layout.Runtime},
		{"config", layout.ConfigFile},
		{"log", layout.LogFile()},
	} {
		fmt.Printf("  %-11s %s\n", line[0], line[1])
	}
	fmt.Println()

	if err := layout.Create(); err != nil {
		report("directories", "FAIL", err.Error())
		healthy = false
	} else {
		report("directories", "ok", fmt.Sprintf("present, mode %o", paths.DirMode))
	}

	// The log is opened before the configuration is read, so that complaints
	// about the configuration have somewhere to go.
	logger, closer := logs.OpenFile(layout.LogFile(), "doctor")
	defer closer.Close()

	settings, problems := config.Load(layout)
	installed := slices.Sorted(maps.Keys(onpath.Integrations()))
	enabled := settings.Enabled(installed)
	problems = append(problems, settings.WrittenAndNotOnPath(layout.ConfigFile, installed)...)
	for _, problem := range problems {
		logger.Warn("configuration", "problem", problem.Error())
	}

	summary := fmt.Sprintf("%d integration(s) on PATH, %d enabled, keep-ended-sessions %s",
		len(installed), len(enabled), settings.KeepEndedSessions)

	switch {
	case len(problems) > 0:
		lines := make([]string, 0, len(problems)+1)
		for _, problem := range problems {
			lines = append(lines, problem.Error())
		}
		lines = append(lines, "running with: "+summary)
		report("config", "FAIL", strings.Join(lines, "\n"))
		healthy = false
	case fileMissing(layout.ConfigFile):
		report("config", "ok", "no file, using defaults — "+summary)
	default:
		report("config", "ok", summary)
	}

	reportCoreBinary(&healthy)

	openedStore, err := sessionstore.Open(layout, settings)
	switch {
	case err != nil:
		report("store", "FAIL", err.Error())
		healthy = false
	default:
		live, liveErr := openedStore.List()
		ended, endedErr := openedStore.ListEnded()
		if problem := errors.Join(liveErr, endedErr); problem != nil {
			report("store", "FAIL", problem.Error())
			healthy = false
		} else {
			report("store", "ok", fmt.Sprintf("%d live session(s), %d ended and still "+
				"resumable, %d forgotten this run", len(live), len(ended), pruned(openedStore, logger)))
			reportLiveness(live, &healthy)
		}
	}

	reportWatcher(layout, &healthy)
	reportIntegrations(layout, enabled, &healthy)
	reportContainers(layout, settings, &healthy)

	fmt.Println()
	fmt.Println("not checked here: whether each agent still runs its hooks. An")
	fmt.Println("agent-integration's `install` says so, and is safe to run again.")

	if healthy {
		return 0
	}
	return 1
}

// report is one line of the check-up, with the rest of a detail that runs on
// under it. The mark is `ok`, `FAIL`, or `--` for a check with nothing to
// judge yet.
func report(label, mark, detail string) {
	lines := strings.Split(detail, "\n")
	fmt.Printf("%-12s %-4s  %s\n", label, mark, lines[0])
	for _, line := range lines[1:] {
		fmt.Printf("%-12s       %s\n", "", strings.TrimRight(line, " "))
	}
}

func fileMissing(path string) bool {
	_, err := os.Stat(path)
	return os.IsNotExist(err)
}

// pruned forgets whatever has outlived keep-ended-sessions, so a store on a
// machine where no session-watcher runs does not only grow.
func pruned(openedStore *sessionstore.SessionStore, logger *slog.Logger) int {
	removed, err := openedStore.ForgetWhatIsTooOld(time.Now().UTC())
	if err != nil {
		logger.Warn("pruning", "problem", err.Error())
	}
	for _, key := range removed {
		logger.Info("forgot an ended session past its welcome", "session", key.String())
	}
	return len(removed)
}

// reportCoreBinary: without it no hook can start a session-watcher, and the
// only sign is a line in the log.
func reportCoreBinary(healthy *bool) {
	found, err := onewatcher.CoreBinary()
	if err != nil {
		report("binary", "FAIL", err.Error())
		*healthy = false
		return
	}
	report("binary", "ok", found)
}

// reportContainers says what the session-watcher would complain about in its
// log, here where a person is looking.
func reportContainers(layout paths.Layout, settings config.Config, healthy *bool) {
	configured, problems := containers.Configured(settings, handshake.ByIntegration(layout, settings))
	if len(problems) == 0 && len(configured) == 0 {
		report("containers", "ok", "none answers `focus`; nothing can be focused, everything else works")
		return
	}
	if len(problems) == 0 {
		names := make([]string, 0, len(configured))
		for _, one := range configured {
			names = append(names, one.Name)
		}
		report("containers", "ok", "outermost first: "+strings.Join(names, ", "))
		return
	}
	lines := make([]string, 0, len(problems))
	for _, problem := range problems {
		lines = append(lines, problem.Error())
	}
	report("containers", "FAIL", strings.Join(lines, "\n"))
	*healthy = false
}

// reportLiveness only looks; ending sessions is the session-watcher's job.
func reportLiveness(live []session.Record, healthy *bool) {
	boot, err := process.BootIdentity()
	if err != nil {
		report("liveness", "FAIL", err.Error())
		*healthy = false
		return
	}

	machine := process.ProcessesOnThisMachine{}
	counts := map[process.Verdict]int{}
	for _, record := range live {
		counts[process.LivenessOf(record, boot, machine)]++
	}

	detail := fmt.Sprintf("boot %s", boot)
	if len(live) > 0 {
		detail += fmt.Sprintf(" — %d running, %d gone but not yet ended, %d cannot tell",
			counts[process.Running], counts[process.Gone], counts[process.CannotTell])
	}
	if ending := process.Ended(live, boot, process.Self(), machine); len(ending) > 0 {
		detail += fmt.Sprintf("\n%d session(s) have ended without saying so; the "+
			"session-watcher will file them", len(ending))
	}
	report("liveness", "ok", detail)
}

// reportWatcher never kills and never starts anything (§A9.2).
func reportWatcher(layout paths.Layout, healthy *bool) {
	if !onewatcher.Running(layout) {
		report("watcher", "ok", "not running — the next hook will start one")
		return
	}
	held, err := onewatcher.WhoHolds(layout)
	if err != nil {
		report("watcher", "FAIL", "something holds the lock but did not say who: "+err.Error())
		*healthy = false
		return
	}

	detail := fmt.Sprintf("pid %d, version %s, since %s",
		held.PID, held.Version, held.Since.Format(time.RFC3339))
	if held.Version != session.Version {
		detail += fmt.Sprintf("\nthis binary is %s — `agent-notify watcher restart` when you are ready",
			session.Version)
	}
	report("watcher", "ok", detail)
}

// reportIntegrations reads the file the session-watcher writes, which works
// even when the session-watcher does not answer.
func reportIntegrations(layout paths.Layout, enabled []string, healthy *bool) {
	written, found := handshake.Read(layout)
	if !found {
		if len(enabled) == 0 {
			report("integrations", "ok", "none on PATH")
			return
		}
		report("integrations", "--", "no report yet — the session-watcher writes one when it starts")
		return
	}

	if len(written.Integrations) == 0 {
		report("integrations", "ok", "none on PATH")
		return
	}

	worst := "ok"
	for _, one := range written.Integrations {
		if one.Problem != "" {
			worst = "FAIL"
			*healthy = false
		}
	}
	report("integrations", worst, fmt.Sprintf("reported by pid %d at %s", written.PID, written.Written))

	for _, one := range written.Integrations {
		fmt.Printf("             %-22s %s\n", one.Name, one.State)
		fmt.Printf("             %-22s %s\n", "", whatItAnswers(one))
		if one.Problem != "" {
			fmt.Printf("             %-22s %s\n", "",
				"rebuild it, then run `agent-notify watcher reload`")
		}
	}
}

func whatItAnswers(one handshake.Integration) string {
	switch {
	case one.Problem != "":
		return "did not say what it answers: " + one.Problem
	case !slices.ContainsFunc(one.Answers.Methods, session.CoreRuns):
		if len(one.Answers.Methods) == 0 {
			return "answers nothing core calls"
		}
		return "answers " + strings.Join(one.Answers.Methods, ", ") + ", none of which core calls"
	default:
		return fmt.Sprintf("answers %s — built against %s",
			strings.Join(one.Answers.Methods, ", "), one.Answers.Version)
	}
}
