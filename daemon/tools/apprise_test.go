package tools_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jumpingmushroom/DiscEcho/daemon/tools"
)

func TestApprise_BuildRichArgs_MarkdownAndAttach(t *testing.T) {
	args, err := tools.BuildAppriseRichArgs("Done", "**body**", "", []string{"ntfys://x"},
		[]string{"https://img/poster.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(args, " ")
	want := "-t Done -b **body** -i markdown --attach https://img/poster.jpg -- ntfys://x"
	if got != want {
		t.Errorf("args mismatch:\nwant %s\ngot  %s", want, got)
	}
}

func TestApprise_BuildRichArgs_NoAttachments(t *testing.T) {
	args, err := tools.BuildAppriseRichArgs("t", "b", "tag1", []string{"ntfys://x"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-i markdown") {
		t.Errorf("missing markdown flag: %v", args)
	}
	if strings.Contains(joined, "--attach") {
		t.Errorf("should have no --attach: %v", args)
	}
	// `--` must precede urls.
	if !strings.HasSuffix(joined, "-- ntfys://x") {
		t.Errorf("urls should follow -- : %v", args)
	}
}

func TestApprise_BuildRichArgs_RejectsDashURL(t *testing.T) {
	if _, err := tools.BuildAppriseRichArgs("t", "b", "", []string{"-x"}, nil); err == nil {
		t.Error("expected error for url starting with -")
	}
	if _, err := tools.BuildAppriseRichArgs("t", "b", "", []string{"ntfys://x"}, []string{"--config"}); err == nil {
		t.Error("expected error for attachment starting with -")
	}
}

func TestApprise_DryRun_RejectsDashURL(t *testing.T) {
	a := tools.NewApprise("/usr/bin/true")
	err := a.DryRun(context.Background(), "--config=/etc/passwd")
	if err == nil {
		t.Fatal("expected url-validation error")
	}
	if !strings.Contains(err.Error(), "must not start with") {
		t.Errorf("want validation message, got %q", err.Error())
	}
}

func TestApprise_Send_RejectsDashURL(t *testing.T) {
	a := tools.NewApprise("/usr/bin/true")
	err := a.Send(context.Background(), []string{"-c", "ntfy://x"}, "t", "b")
	if err == nil {
		t.Fatal("expected url-validation error")
	}
}

func TestApprise_Name(t *testing.T) {
	a := tools.NewApprise("/usr/local/bin/apprise")
	if a.Name() != "apprise" {
		t.Errorf("name: %q", a.Name())
	}
}

func TestApprise_FailureSwallowed(t *testing.T) {
	a := tools.NewApprise("/usr/bin/false")
	err := a.Run(context.Background(), []string{"-t", "x", "-b", "y", "ntfys://z"}, nil, "", tools.NopSink{})
	if err != nil {
		t.Errorf("apprise should swallow exec errors, got %v", err)
	}
}

func TestApprise_DryRun_OK(t *testing.T) {
	stub := writeStubBin(t, 0, "")
	a := tools.NewApprise(stub)
	if err := a.DryRun(context.Background(), "ntfy://example.com/topic"); err != nil {
		t.Fatalf("expected nil; got %v", err)
	}
}

func TestApprise_DryRun_BadURL(t *testing.T) {
	stub := writeStubBin(t, 1, "Could not load URL\n")
	a := tools.NewApprise(stub)
	err := a.DryRun(context.Background(), "bogus://nope")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "Could not load URL") {
		t.Fatalf("error must surface stderr; got %q", err.Error())
	}
}

func TestApprise_Send_OK(t *testing.T) {
	stub := writeStubBin(t, 0, "")
	a := tools.NewApprise(stub)
	if err := a.Send(context.Background(), []string{"ntfy://x"}, "title", "body"); err != nil {
		t.Fatalf("expected nil; got %v", err)
	}
}

func TestApprise_Send_Failure(t *testing.T) {
	stub := writeStubBin(t, 1, "delivery failed\n")
	a := tools.NewApprise(stub)
	err := a.Send(context.Background(), []string{"ntfy://x"}, "title", "body")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "delivery failed") {
		t.Fatalf("error must surface stderr; got %q", err.Error())
	}
}

// writeStubBin writes a tiny shell script to a temp dir that exits with
// the given code and prints stderr to stderr. Returns the path.
func writeStubBin(t *testing.T, exitCode int, stderr string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "apprise-stub.sh")
	script := fmt.Sprintf("#!/bin/sh\nprintf %%s %q >&2\nexit %d\n", stderr, exitCode)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	return path
}
