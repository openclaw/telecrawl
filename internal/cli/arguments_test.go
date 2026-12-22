package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFlagsOnlyCommandsRejectPositionalArgumentsBeforeEffects(t *testing.T) {
	for _, command := range []string{
		"doctor", "status", "chats", "folders", "contacts", "contacts export",
		"topics", "messages", "import", "backup init", "backup push",
		"backup pull", "backup status", "backup snapshots",
	} {
		t.Run(command, func(t *testing.T) {
			root := t.TempDir()
			args := []string{"--db", filepath.Join(root, "archive.db"), "--source", filepath.Join(root, "source")}
			args = append(args, strings.Fields(command)...)
			if strings.HasPrefix(command, "backup ") {
				args = append(args, "--config", filepath.Join(root, "config.json"),
					"--repo", filepath.Join(root, "repo"), "--identity", filepath.Join(root, "age.key"),
					"--remote", filepath.Join(root, "remote"), "--no-push")
			}
			args = append(args, "unexpected", "--unknown")
			ctx, cancel := context.WithCancel(t.Context())
			cancel() // Prevent command execution on an implementation that accepts the arguments.
			var stdout, stderr bytes.Buffer
			err := Run(ctx, args, &stdout, &stderr)
			if err == nil || ExitCode(err) != 2 {
				t.Errorf("want usage error, got %v", err)
			}
			if stdout.Len() != 0 {
				t.Errorf("unexpected output: %q", stdout.String())
			}
			entries, err := os.ReadDir(root)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Errorf("invalid command created %d filesystem entries", len(entries))
			}
		})
	}
}

func argumentHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	return root
}

func TestRegisteredArguments(t *testing.T) {
	root := argumentHome(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // Even a regression must not run an import or upload.
	var options, values, checks int
	check := func(args []string, wantHelp, wantError string) {
		t.Helper()
		checks++
		var out bytes.Buffer
		err := Run(ctx, args, &out, io.Discard)
		if wantError != "" {
			if ExitCode(err) != 2 || !strings.Contains(err.Error(), wantError) || out.Len() != 0 {
				t.Errorf("%q: expected usage error naming %s, got %v, stdout %q", args, wantError, err, out.String())
			}
		} else if err != nil || !strings.Contains(out.String(), wantHelp) {
			t.Errorf("%q: expected help containing %q, got %v, stdout %q", args, wantHelp, err, out.String())
		}
	}
	walk := func(name string, fs *flag.FlagSet) {
		path := strings.Fields(name)
		want := "usage: telecrawl [global options] " + name
		if name == "" {
			want = "usage:"
		} else {
			check(append([]string{"help"}, path...), want, "")
		}
		for _, h := range []string{"-h", "--help"} {
			check(append(path, h), want, "")
			check(append([]string{h}, path...), want, "")
		}
		if name == "search" {
			path = append(path, "fixture")
		}
		fs.VisitAll(func(f *flag.Flag) {
			options++
			key := "--" + f.Name
			for _, h := range []string{"-h", "--help"} {
				check(append(path, key, h), want, "")
				check(append(path, key+"=", h), want, "")
			}
			for _, prefix := range []string{"--", "-"} {
				option := prefix + f.Name
				check(append(path, option+"="), "", key)
				check(append(path, option+"= \t"), "", key)
				if isBool(f) {
					continue
				}
				check(append(path, option), "", "-"+f.Name)
				for _, value := range []string{"", " \t", "\u2003", "--", "-other"} {
					check(append(path, option, value), "", key)
				}
				check(append(path, option, "", option, "1"), "", key)
			}
			if !isBool(f) {
				values++
			}
		})
	}

	r := &runtime{ctx: ctx, stdout: io.Discard, stderr: io.Discard}
	walk("", r.globalFlags().FlagSet)
	for name, run := range commands {
		cmd := &command{FlagSet: newFlags(name), help: true}
		if err := run(r, cmd); err != flag.ErrHelp {
			t.Fatalf("%s did not stop after registering flags: %v", name, err)
		}
		walk(name, cmd.FlagSet)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected filesystem effects: %v, %v", entries, err)
	}
	t.Logf("root + %d commands, %d options (%d value options), %d invocations", len(commands), options, values, checks)
}

func TestHelpPrecedence(t *testing.T) {
	root := argumentHome(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--db", "--help", "messages"}, "messages"},
		{[]string{"--source", "-h", "contacts", "export"}, "contacts export"},
		{[]string{"--db", "backup", "search", "query", "--help"}, "search"},
		{[]string{"--version", "metadata", "junk", "-h"}, "metadata"},
		{[]string{"--db=", "backup", "--help", "pull", "--restore"}, "backup pull"},
		{[]string{"--help", "--", "backup", "pull"}, "backup pull"},
		{[]string{"backup", "init", "--repo", "share", "--no-push", "--config", "--help"}, "backup init"},
		{[]string{"--json", "message", "--event-id", "-h"}, "message"},
	} {
		var out bytes.Buffer
		err := Run(t.Context(), tc.args, &out, io.Discard)
		if err != nil || !strings.HasPrefix(out.String(), "usage: telecrawl [global options] "+tc.want) {
			t.Errorf("%q: got %q, %v", tc.args, out.String(), err)
		}
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("help wrote files: %v, %v", entries, err)
	}
}

func TestArgumentBoundaries(t *testing.T) {
	argumentHome(t)
	for _, args := range [][]string{
		{""},
		{"backup", " "},
		{"metadata", ""},
		{"version", " "},
		{"--db", "", "messages"},
		{"--source=", "import"},
		{"--", "--help"},
		{"--", "messages", "--help"},
		{"--", "search", "-term"},
		{"backup", "pull", "--", "-h"},
	} {
		if err := Run(t.Context(), args, io.Discard, io.Discard); ExitCode(err) != 2 {
			t.Errorf("%q: expected usage error, got %v", args, err)
		}
	}
	for _, args := range [][]string{nil, {""}, {" \t", "--pinned"}, {"--chat", "1", ""}, {"--", " "}, {"--", "--help", "-h"}} {
		if _, err := messageFilter(&command{FlagSet: newFlags("search"), args: args}); ExitCode(err) != 2 {
			t.Errorf("search %q: expected usage error, got %v", args, err)
		}
	}
	args := []string{"--chat=-100", "--sender=--help", "--", "-h"}
	filter, err := messageFilter(&command{FlagSet: newFlags("search"), args: args})
	if err != nil || filter.ChatJID != "-100" || filter.Sender != "--help" || filter.Query != "-h" {
		t.Fatalf("literal arguments: %+v, %v", filter, err)
	}
	db := filterFixture(t)
	for _, query := range [][]string{{"search", "--", "--help"}, {"--", "search", "--", "-term"}} {
		var out bytes.Buffer
		if err := Run(t.Context(), append([]string{"--db", db}, query...), &out, io.Discard); err != nil || !json.Valid(out.Bytes()) {
			t.Fatalf("literal query %q: %q, %v", query, out.String(), err)
		}
	}
}
