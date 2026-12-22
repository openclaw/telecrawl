package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

type command struct {
	*flag.FlagSet
	args     []string
	help     bool
	required map[string]string
}

var commands = map[string]func(*runtime, *command) error{
	"metadata":         (*runtime).runMetadata,
	"version":          (*runtime).runVersion,
	"import":           (*runtime).runImport,
	"sync":             (*runtime).runImport,
	"wiretap":          (*runtime).runImport,
	"doctor":           (*runtime).runDoctor,
	"status":           (*runtime).runStatus,
	"chats":            (*runtime).runChats,
	"folders":          (*runtime).runFolders,
	"contacts":         (*runtime).runContacts,
	"contacts export":  (*runtime).runContactsExport,
	"topics":           (*runtime).runTopics,
	"messages":         (*runtime).runMessages,
	"search":           (*runtime).runMessages,
	"message":          (*runtime).runExact,
	"revisions":        (*runtime).runExact,
	"media":            (*runtime).runExact,
	"backup init":      (*runtime).runBackup,
	"backup push":      (*runtime).runBackup,
	"backup pull":      (*runtime).runBackup,
	"backup status":    (*runtime).runBackup,
	"backup snapshots": (*runtime).runBackup,
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func (r *runtime) globalFlags() *command {
	fs := &command{FlagSet: newFlags("telecrawl")}
	fs.BoolVar(&r.json, "json", false, "")
	fs.StringVar(&r.dbPath, "db", defaultDBPath(), "")
	fs.StringVar(&r.source, "source", "", "")
	fs.BoolVar(&r.version, "version", false, "")
	return fs
}

// No Telecrawl option currently documents clearing a field with "".
var allowEmpty = map[string]bool{}

func isBool(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

var negativeNumber = regexp.MustCompile(`^-[0-9]+(\.[0-9]+)?$`)

func (fs *command) isValue(arg string) bool {
	return !strings.HasPrefix(arg, "-") || (negativeNumber.MatchString(arg) && fs.Lookup(arg[1:]) == nil)
}

// Inspect every occurrence before flag.Parse loses the distinction between a
// missing value and the next option, or a later flag overwrites an empty one.
func (fs *command) scanFlags(args []string) ([]string, error) {
	rest := args
	for len(rest) > 0 && !fs.isValue(rest[0]) && rest[0] != "--" {
		option, value, inline := strings.Cut(rest[0], "=")
		name := strings.TrimLeft(option, "-")
		rest = rest[1:]
		f := fs.Lookup(name)
		if f == nil {
			if fs.help {
				continue
			}
			if fs.Name() == "search" {
				return nil, usageErr(fmt.Errorf("unknown option %q (put -- before dash-prefixed text to search for it)", option))
			}
			break // Preserve flag.Parse diagnostics for unknown options.
		}
		if !inline {
			if isBool(f) {
				continue
			}
			if len(rest) == 0 {
				break // A trailing flag already gets a missing-argument error from flag.Parse.
			}
			if !fs.isValue(rest[0]) {
				if fs.help {
					continue
				}
				return nil, usageErr(fmt.Errorf("--%s needs a value (only negative numbers may start with a dash here, otherwise use --%s=-value)", name, name))
			}
			value, rest = rest[0], rest[1:]
		}
		if fs.help || strings.TrimSpace(value) != "" || (value == "" && allowEmpty[fs.Name()+" --"+name]) {
			continue
		}
		if message := fs.required[name]; message != "" {
			return nil, usageErr(errors.New(message))
		}
		return nil, usageErr(fmt.Errorf("--%s needs a value (pass nonblank text or omit optional flags)", name))
	}
	return rest, nil
}

func (fs *command) parseFlags(args []string) ([]string, error) {
	rest, err := fs.scanFlags(args)
	if err != nil || fs.help {
		return rest, err
	}
	// Go's flag parser would otherwise treat a negative positional as a flag.
	if len(rest) > 0 && negativeNumber.MatchString(rest[0]) {
		args = slices.Insert(slices.Clip(args), len(args)-len(rest), "--")
	}
	if err := fs.Parse(args); err != nil {
		return nil, usageErr(err)
	}
	return fs.Args(), nil
}

func Run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	r := &runtime{ctx: ctx, stdout: stdout, stderr: stderr}
	before := args
	if i := slices.Index(args, "--"); i >= 0 {
		before = args[:i]
	}
	help := slices.Contains(before, "--help") || slices.Contains(before, "-h")
	global := r.globalFlags()
	global.help = help
	rest, err := global.parseFlags(args)
	if err != nil {
		return err
	}
	// A global -- ends help detection. The command consumes its own --.
	if len(args)-len(rest) <= len(before) && len(rest) > 0 && rest[0] == "help" {
		help, rest = true, rest[1:]
	}
	if help && len(rest) > 0 {
		// Preserve the command in "--help -- backup pull" and skip help
		// between command words in "backup --help pull".
		if rest[0] == "--" {
			rest = rest[1:]
		} else {
			if i := slices.Index(rest, "--"); i >= 0 {
				rest = rest[:i]
			}
			rest = slices.DeleteFunc(slices.Clone(rest), func(s string) bool { return s == "--help" || s == "-h" })
		}
	}
	if r.version && !help {
		rest = append([]string{"version"}, rest...)
	}
	if len(rest) == 0 {
		printUsage(stdout)
		return nil
	}
	name, rest := rest[0], rest[1:]
	run := commands[name]
	if strings.Contains(name, " ") {
		run = nil
	} else if len(rest) > 0 && commands[name+" "+rest[0]] != nil {
		name, rest = name+" "+rest[0], rest[1:]
		run = commands[name]
	}
	if name == "backup" {
		if help {
			_, _ = io.WriteString(stdout, "usage: telecrawl backup init|push|pull|status|snapshots\n")
			return nil
		}
		return usageErr(errors.New("backup needs a subcommand (init, push, pull, status, snapshots)"))
	}
	if run == nil {
		if help {
			printUsage(stdout)
			return nil
		}
		if strings.TrimSpace(name) == "" {
			return usageErr(errors.New("telecrawl needs a command (use --help to list commands)"))
		}
		return usageErr(fmt.Errorf("unknown command %q", name))
	}
	cmd := &command{FlagSet: newFlags(name), args: rest, help: help}
	if err := run(r, cmd); err != flag.ErrHelp {
		return err
	}
	return cmd.printHelp(stdout)
}

func (c *command) parse() error {
	if c.help {
		return flag.ErrHelp
	}
	args := c.args
	search := c.Name() == "search"
	// Search also accepts its query before the filters.
	var query []string
	if search && len(args) > 0 && c.isValue(args[0]) {
		query, args = args[:1:1], args[1:]
	}
	rest, err := c.parseFlags(args)
	if err != nil {
		return err
	}
	if !search && len(rest) != 0 {
		return usageErr(fmt.Errorf("%s takes flags only", c.Name()))
	}
	for name, message := range c.required {
		if c.Lookup(name).Value.String() == "" {
			return usageErr(errors.New(message))
		}
	}
	c.args = append(query, rest...)
	if search && (len(c.args) != 1 || strings.TrimSpace(c.args[0]) == "") {
		return usageErr(errors.New("search needs one nonblank query (use -- before a query starting with a dash)"))
	}
	return nil
}

func (c *command) printHelp(w io.Writer) error {
	var out strings.Builder
	out.WriteString("usage: telecrawl [global options] " + c.Name())
	if c.Name() == "search" {
		out.WriteString(" QUERY")
	}
	c.VisitAll(func(f *flag.Flag) {
		option := "--" + f.Name
		if !isBool(f) {
			value, _ := flag.UnquoteUsage(f)
			option += " " + strings.ToUpper(value)
		}
		if _, required := c.required[f.Name]; !required {
			option = "[" + option + "]"
		}
		out.WriteString(" " + option)
	})
	out.WriteByte('\n')
	if c.Lookup("restore") != nil {
		out.WriteString("--restore replaces the entire existing archive.\n")
	}
	_, err := io.WriteString(w, out.String())
	return err
}
