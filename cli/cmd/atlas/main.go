package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"atlas/cli/internal/atlas"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "atlas: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	var rootOverride string
	for len(args) > 0 {
		if args[0] == "--root" && len(args) >= 2 {
			rootOverride = args[1]
			if rootOverride == "" {
				return errors.New("--root requires a vault path")
			}
			args = args[2:]
			continue
		}
		if strings.HasPrefix(args[0], "--root=") {
			rootOverride = strings.TrimPrefix(args[0], "--root=")
			if rootOverride == "" {
				return errors.New("--root requires a vault path")
			}
			args = args[1:]
			continue
		}
		break
	}

	cmd := "week"
	if len(args) > 0 && (!strings.HasPrefix(args[0], "-") || args[0] == "--version" || args[0] == "--help" || args[0] == "-h") {
		cmd = args[0]
		args = args[1:]
	}

	switch cmd {
	case "help", "--help", "-h":
		printUsage(stdout)
		return nil
	case "version", "--version":
		fmt.Fprintf(stdout, "atlas %s\n", version)
		return nil
	case "init":
		const usage = "atlas init <folder>"
		fs := flag.NewFlagSet("init", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, usage)
			return nil
		} else if err != nil {
			return fmt.Errorf("%w (usage: %s)", err, usage)
		}
		if fs.NArg() != 1 || rootOverride != "" {
			return errors.New("usage: " + usage)
		}
		path, err := atlas.InitVault(fs.Arg(0))
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Initialized Atlas vault at %s\n", path)
		return nil
	}

	root, err := atlas.ResolveRoot(rootOverride)
	if err != nil {
		return err
	}

	switch cmd {
	case "week":
		return cmdWeek(root, args, stdout)
	case "todo", "todos":
		return cmdTodo(root, args, stdout)
	case "projects":
		return cmdProjects(root, args, stdout)
	case "show":
		return cmdShow(root, args, stdout)
	case "search":
		return atlas.RunSearch(root, args, stdout, stderr)
	case "index":
		return atlas.RunIndex(root, stdout, stderr)
	case "check":
		return cmdCheck(root, args, stdout)
	case "backup":
		return cmdBackup(root, args, stdout)
	default:
		return fmt.Errorf("unknown command %q (run `atlas help`)", cmd)
	}
}

func cmdWeek(root string, args []string, stdout io.Writer) error {
	portable, err := atlas.PortableProfile(root)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("week", flag.ContinueOnError)
	days := fs.Int("days", 7, "retrospective window in days")
	asJSON := fs.Bool("json", false, "output JSON")
	useT3 := fs.Bool("t3", !portable, "include local T3 threads")
	if err := fs.Parse(args); err != nil {
		return err
	}
	v, err := atlas.LoadVault(root)
	if err != nil {
		return err
	}
	now := time.Now()
	t3 := atlas.T3Snapshot{Sessions: []atlas.T3Session{}, Note: "T3 integration disabled"}
	if *useT3 {
		t3 = atlas.QueryT3Sessions(atlas.DefaultT3DatabasePath(), v, now, *days)
	}
	rep := atlas.BuildWeekReport(v, now, *days, t3)
	if *asJSON {
		return atlas.WriteJSON(stdout, rep)
	}
	atlas.RenderWeek(stdout, rep)
	return nil
}

func cmdTodo(root string, args []string, stdout io.Writer) error {
	sub := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		args = args[1:]
	}

	switch sub {
	case "list":
		fs := flag.NewFlagSet("todo list", flag.ContinueOnError)
		all := fs.Bool("all", true, "include parked todos")
		activeOnly := fs.Bool("active", false, "exclude parked todos")
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args); err != nil {
			return err
		}
		v, err := atlas.LoadVault(root)
		if err != nil {
			return err
		}
		includeParked := *all && !*activeOnly
		if *asJSON {
			var out []atlas.Effort
			for _, e := range v.Efforts {
				if e.Status == "done" || !e.HasTodo() {
					continue
				}
				if e.Status == "parked" && !includeParked {
					continue
				}
				ec := e
				ec.Body = ""
				out = append(out, ec)
			}
			if out == nil {
				out = []atlas.Effort{}
			}
			return atlas.WriteJSON(stdout, out)
		}
		atlas.RenderTodos(stdout, v.Efforts, includeParked)
		return nil

	case "add":
		fs := flag.NewFlagSet("todo add", flag.ContinueOnError)
		todoText := fs.String("todo", "", "explicit next action text (defaults to title)")
		id := fs.String("id", "", "explicit effort ID (e.g. DEMO-001)")
		status := fs.String("status", "active", "initial status (active, waiting, parked)")
		summary := fs.String("summary", "", "optional effort summary")
		asJSON := fs.Bool("json", false, "output JSON")
		pos, err := parseInterspersedFlags(fs, args)
		if err != nil {
			return err
		}
		if len(pos) < 2 {
			return errors.New("usage: atlas todo add <project> <title> [--todo <text>] [--id <ID>] [--status active|waiting|parked]")
		}
		v, err := atlas.LoadVault(root)
		if err != nil {
			return err
		}
		eff, err := atlas.CreateEffortWithTodo(v, atlas.AddTodoParams{
			ProjectID: pos[0],
			EffortID:  *id,
			Title:     strings.Join(pos[1:], " "),
			Todo:      *todoText,
			Status:    *status,
			Summary:   *summary,
		})
		if err != nil {
			return err
		}
		if *asJSON {
			return atlas.WriteJSON(stdout, eff)
		}
		fmt.Fprintf(stdout, "Created %s [%s] -> %s\n", eff.ID, eff.Project, eff.RelPath)
		return nil

	case "set":
		if len(args) < 2 {
			return errors.New("usage: atlas todo set <id-or-slug> <todo-text>")
		}
		v, err := atlas.LoadVault(root)
		if err != nil {
			return err
		}
		eff, err := atlas.SetEffortTodo(v, args[0], strings.Join(args[1:], " "), "")
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Updated todo on %s [%s]\n", eff.ID, eff.RelPath)
		return nil

	case "done":
		if len(args) != 1 {
			return errors.New("usage: atlas todo done <id-or-slug>")
		}
		v, err := atlas.LoadVault(root)
		if err != nil {
			return err
		}
		eff, err := atlas.CompleteEffortTodo(v, args[0], "")
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Marked %s done (%s)\n", eff.ID, eff.RelPath)
		return nil

	case "clear":
		if len(args) != 1 {
			return errors.New("usage: atlas todo clear <id-or-slug>")
		}
		v, err := atlas.LoadVault(root)
		if err != nil {
			return err
		}
		eff, err := atlas.ClearEffortTodo(v, args[0], "")
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Cleared todo on %s (%s)\n", eff.ID, eff.RelPath)
		return nil

	default:
		return fmt.Errorf("unknown todo subcommand %q (expected list, add, set, done, clear)", sub)
	}
}

func cmdProjects(root string, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("projects", flag.ContinueOnError)
	all := fs.Bool("all", false, "include archived projects")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	v, err := atlas.LoadVault(root)
	if err != nil {
		return err
	}
	if *asJSON {
		var out []atlas.Project
		for _, p := range v.Projects {
			if p.Status == "archived" && !*all {
				continue
			}
			pc := p
			pc.Body = ""
			out = append(out, pc)
		}
		return atlas.WriteJSON(stdout, out)
	}
	atlas.RenderProjects(stdout, v.Projects, *all)
	return nil
}

func cmdShow(root string, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: atlas show <project-or-effort-id> [--json]")
	}
	v, err := atlas.LoadVault(root)
	if err != nil {
		return err
	}
	query := pos[0]
	if proj, err := atlas.FindProject(v, query); err == nil {
		var pe []atlas.Effort
		for _, e := range v.Efforts {
			if e.Project == proj.ID {
				ec := e
				ec.Body = ""
				pe = append(pe, ec)
			}
		}
		if *asJSON {
			return atlas.WriteJSON(stdout, map[string]any{
				"project": proj,
				"efforts": pe,
			})
		}
		atlas.RenderShowProject(stdout, *proj, pe)
		return nil
	}
	eff, err := atlas.FindEffort(v, query)
	if err != nil {
		return fmt.Errorf("%q not found as project or effort", query)
	}
	if *asJSON {
		return atlas.WriteJSON(stdout, eff)
	}
	atlas.RenderShowEffort(stdout, *eff)
	return nil
}

func cmdCheck(root string, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	res := atlas.CheckVault(root)
	if *asJSON {
		_ = atlas.WriteJSON(stdout, res)
	} else {
		atlas.RenderCheck(stdout, res)
	}
	if !res.Valid {
		return fmt.Errorf("%d validation issue(s) found", len(res.Issues))
	}
	return nil
}

func cmdBackup(root string, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	dest := fs.String("dest", "", "backup base directory (defaults to ~/Backups/atlas)")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	m, err := atlas.RunBackup(root, *dest, time.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return atlas.WriteJSON(stdout, m)
	}
	fmt.Fprintf(stdout, "✓ Verified backup saved to %s (%d bytes, HEAD %s, fsck OK)\n",
		m.BundlePath, m.BundleBytes, m.HeadCommit[:min(12, len(m.HeadCommit))])
	return nil
}

// parseInterspersedFlags allows flags after positional args (unlike stdlib flag.Parse).
func parseInterspersedFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var flagArgs, posArgs []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			posArgs = append(posArgs, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flagArgs = append(flagArgs, a)
			if !strings.Contains(a, "=") {
				name := strings.TrimLeft(a, "-")
				if f := fs.Lookup(name); f != nil {
					type boolFlag interface{ IsBoolFlag() bool }
					if bf, ok := f.Value.(boolFlag); !ok || !bf.IsBoolFlag() {
						if i+1 < len(args) {
							i++
							flagArgs = append(flagArgs, args[i])
						}
					}
				}
			}
		} else {
			posArgs = append(posArgs, a)
		}
	}
	if err := fs.Parse(flagArgs); err != nil {
		return nil, err
	}
	posArgs = append(posArgs, fs.Args()...)
	return posArgs, nil
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `atlas — pure-Markdown personal knowledge vault & project control plane

Usage:
  atlas init <folder>                    Create a portable vault in a new folder
  atlas version                          Show the CLI version
  atlas [week] [--days 7] [--json] [--t3] Weekly overview: todos, active efforts, done, optional T3 threads
  atlas todo [list] [--active] [--json]  List personal user-owned todos
  atlas todo add <project> <title> [--todo <text>] [--id <ID>] [--status active|waiting|parked]
  atlas todo set <id-or-slug> <text>     Update an effort's personal todo
  atlas todo done <id-or-slug>           Mark an effort done and clear its todo
  atlas todo clear <id-or-slug>          Clear personal todo without closing the effort
  atlas projects [--all] [--json]        List registered projects and workspace paths
  atlas show <id-or-slug> [--json]       Inspect a project or effort
  atlas search <query...>                Hybrid BM25 + semantic search via isolated qmd-local
  atlas index                            Refresh isolated QMD index & embeddings
  atlas check [--json]                   Validate schemas, policies, workspaces, and links
  atlas backup [--dest <dir>] [--json]   Create & git-fsck verify a full bundle backup
`)
}
