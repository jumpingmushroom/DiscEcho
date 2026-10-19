package tools

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/jumpingmushroom/DiscEcho/daemon/state"
)

// Apprise wraps the apprise CLI for sending notifications.
//
// Per spec §8, Apprise failures NEVER fail the job. Run logs warn-level
// messages on each failure and returns nil to the caller.
type Apprise struct {
	bin string
}

// NewApprise returns an Apprise that runs <bin>. Empty defaults to
// "apprise" (resolved via PATH).
func NewApprise(bin string) *Apprise {
	if bin == "" {
		bin = "apprise"
	}
	return &Apprise{bin: bin}
}

func (a *Apprise) Name() string { return "apprise" }

// Run forwards args verbatim to the apprise CLI. Caller is responsible
// for constructing args (see BuildAppriseRichArgs). On exec error, logs
// warn and returns nil so the orchestrator's notify step still
// succeeds.
func (a *Apprise) Run(ctx context.Context, args []string, env map[string]string,
	workdir string, sink Sink) error {

	cmd := exec.CommandContext(ctx, a.bin, args...)
	if workdir != "" {
		cmd.Dir = workdir
	}
	if len(env) > 0 {
		envSlice := cmd.Environ()
		for k, v := range env {
			envSlice = append(envSlice, k+"="+v)
		}
		cmd.Env = envSlice
	}

	out, err := cmd.CombinedOutput()
	if err != nil {
		sink.Log(state.LogLevelWarn, "apprise failed: %v: %s", err, string(out))
		return nil
	}
	sink.Log(state.LogLevelInfo, "apprise: notification sent")
	return nil
}

// validateURLArg rejects strings that the apprise CLI would interpret
// as a flag rather than a target URL. We refuse anything that starts
// with "-" so a user-supplied "--config" or "-c" can't smuggle CLI
// flags through positional args.
func validateURLArg(url string) error {
	url = strings.TrimSpace(url)
	if url == "" {
		return fmt.Errorf("empty url")
	}
	if strings.HasPrefix(url, "-") {
		return fmt.Errorf("invalid url: must not start with %q", "-")
	}
	return nil
}

// DryRun runs `apprise --dry-run -t "DiscEcho test" -b "..." -- <url>`
// and surfaces stderr on non-zero exit. Used by the settings UI to
// validate Apprise URLs before saving.
//
// Unlike Run (which is for in-pipeline notify steps and intentionally
// swallows failures), DryRun returns the first stderr line on failure
// so the caller can surface it to the user.
func (a *Apprise) DryRun(ctx context.Context, url string) error {
	if err := validateURLArg(url); err != nil {
		return fmt.Errorf("apprise dry-run: %w", err)
	}
	// `--` ends flag parsing so a URL beginning with `-` (already
	// rejected above as a defense in depth) cannot become a flag.
	args := []string{"--dry-run", "-t", "DiscEcho test", "-b", "Validating URL.", "--", url}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, a.bin, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(firstLine(stderr.String()))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("apprise dry-run: %s", msg)
	}
	return nil
}

// Send runs `apprise -t <title> -b <body> -- <urls...>` and surfaces
// stderr on non-zero exit. Used by the settings UI's "Test" button.
//
// Same error-surfacing semantics as DryRun — distinct from the
// pipeline-side Run which swallows.
func (a *Apprise) Send(ctx context.Context, urls []string, title, body string) error {
	for _, u := range urls {
		if err := validateURLArg(u); err != nil {
			return fmt.Errorf("apprise send: %w", err)
		}
	}
	args := append([]string{"-t", title, "-b", body, "--"}, urls...)
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, a.bin, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(firstLine(stderr.String()))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("apprise send: %s", msg)
	}
	return nil
}

// firstLine returns the first newline-delimited line of s.
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// BuildAppriseRichArgs constructs argv for a Markdown notification with
// optional image attachments. The body is sent as Markdown (`-i markdown`)
// so rich services (Discord, Telegram, Slack, ntfy) render headers/bold/links
// while plain-text targets still get a readable message. Each attachment is
// passed via `--attach <url>` (apprise fetches the image itself).
//
// Every url and attachment is validated against validateURLArg (rejects a
// leading `-`) so neither can smuggle a CLI flag; a bad value returns an
// error so the caller can drop attachments and retry rather than send junk.
// The `--` separator after the flags keeps positional urls out of flag
// parsing even though they're already validated.
func BuildAppriseRichArgs(title, body, tag string, urls, attachments []string) ([]string, error) {
	for _, a := range attachments {
		if err := validateURLArg(a); err != nil {
			return nil, fmt.Errorf("apprise attach: %w", err)
		}
	}
	for _, u := range urls {
		if err := validateURLArg(u); err != nil {
			return nil, fmt.Errorf("apprise url: %w", err)
		}
	}
	args := []string{"-t", title, "-b", body, "-i", "markdown"}
	for _, a := range attachments {
		args = append(args, "--attach", a)
	}
	if tag != "" {
		args = append(args, "--tag", tag)
	}
	args = append(args, "--")
	args = append(args, urls...)
	return args, nil
}
