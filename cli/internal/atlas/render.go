package atlas

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

type styler struct {
	enabled bool
}

func newStyler(w io.Writer) styler {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return styler{enabled: false}
	}
	f, ok := w.(*os.File)
	if !ok {
		return styler{enabled: false}
	}
	st, err := f.Stat()
	if err != nil {
		return styler{enabled: false}
	}
	return styler{enabled: (st.Mode() & os.ModeCharDevice) != 0}
}

func (s styler) bold(txt string) string {
	if !s.enabled {
		return txt
	}
	return "\x1b[1m" + txt + "\x1b[0m"
}

func (s styler) dim(txt string) string {
	if !s.enabled {
		return txt
	}
	return "\x1b[2m" + txt + "\x1b[0m"
}

func (s styler) cyan(txt string) string {
	if !s.enabled {
		return txt
	}
	return "\x1b[36m" + txt + "\x1b[0m"
}

func (s styler) green(txt string) string {
	if !s.enabled {
		return txt
	}
	return "\x1b[32m" + txt + "\x1b[0m"
}

func (s styler) yellow(txt string) string {
	if !s.enabled {
		return txt
	}
	return "\x1b[33m" + txt + "\x1b[0m"
}

func (s styler) red(txt string) string {
	if !s.enabled {
		return txt
	}
	return "\x1b[31m" + txt + "\x1b[0m"
}

func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func RenderWeek(w io.Writer, rep WeekReport) {
	st := newStyler(w)
	fmt.Fprintf(w, "%s  %s\n", st.bold("ATLAS — WEEKLY OVERVIEW"), st.dim(fmt.Sprintf("(window: %dd since %s)", rep.WindowDays, rep.CutoffDate)))

	// 1. Personal Todos
	fmt.Fprintf(w, "\n%s (%d)\n", st.bold("Your Todos"), len(rep.Todos))
	if len(rep.Todos) == 0 {
		fmt.Fprintf(w, "  %s\n", st.dim("No active personal todos."))
	} else {
		for _, e := range rep.Todos {
			fmt.Fprintf(w, "  • %s %s %s\n", st.cyan(e.ID), st.dim("["+e.Project+"]"), e.Title)
			if e.Todo != nil {
				fmt.Fprintf(w, "    → %s\n", *e.Todo)
			}
		}
	}

	if len(rep.ParkedTodos) > 0 {
		fmt.Fprintf(w, "\n%s (%d)\n", st.bold("Parked Todos"), len(rep.ParkedTodos))
		for _, e := range rep.ParkedTodos {
			todoTxt := ""
			if e.Todo != nil {
				todoTxt = *e.Todo
			}
			fmt.Fprintf(w, "  • %s %s %s\n", st.yellow(e.ID), st.dim("["+e.Project+"]"), todoTxt)
		}
	}

	// 2. Active & Waiting Efforts (without duplicating full todo text)
	var contextEfforts []Effort
	for _, e := range rep.ActiveEfforts {
		if !e.HasTodo() {
			contextEfforts = append(contextEfforts, e)
		}
	}
	if len(contextEfforts) > 0 {
		fmt.Fprintf(w, "\n%s (%d)\n", st.bold("Active & Waiting Efforts (No Personal Todo)"), len(contextEfforts))
		for _, e := range contextEfforts {
			badge := st.green(e.Status)
			if e.Status == "waiting" {
				badge = st.yellow(e.Status)
			}
			fmt.Fprintf(w, "  • %s %s (%s, %s) — %s\n", st.cyan(e.ID), st.dim("["+e.Project+"]"), badge, e.UpdatedOn, e.Summary)
		}
	}

	// 3. Done Recently
	fmt.Fprintf(w, "\n%s (%d)\n", st.bold(fmt.Sprintf("Done in Last %dd", rep.WindowDays)), len(rep.DoneRecently))
	if len(rep.DoneRecently) == 0 {
		fmt.Fprintf(w, "  %s\n", st.dim("None in this window."))
	} else {
		for _, e := range rep.DoneRecently {
			cdate := e.UpdatedOn
			if e.CompletedOn != nil && *e.CompletedOn != "" {
				cdate = *e.CompletedOn
			}
			fmt.Fprintf(w, "  ✓ %s %s %s %s\n", st.green(cdate), st.cyan(e.ID), st.dim("["+e.Project+"]"), e.Title)
		}
	}

	// 4. Live & Recent T3 Threads
	if rep.T3.Available && len(rep.T3.Sessions) > 0 {
		fmt.Fprintf(w, "\n%s (%d)\n", st.bold("T3 Threads (Local Projection)"), len(rep.T3.Sessions))
		for _, s := range rep.T3.Sessions {
			projLabel := s.ProjectName
			if s.ProjectID != "" {
				projLabel = s.ProjectID
			}
			fmt.Fprintf(w, "  • [%s] %s — %s %s\n", s.Status, st.dim(projLabel), s.Title, st.dim("("+s.ID+")"))
		}
	}
}

func RenderTodos(w io.Writer, efforts []Effort, includeParked bool) {
	st := newStyler(w)
	count := 0
	for _, e := range efforts {
		if e.Status == "done" || !e.HasTodo() {
			continue
		}
		if e.Status == "parked" && !includeParked {
			continue
		}
		count++
		badge := e.Status
		if e.Status == "parked" {
			badge = st.yellow("parked")
		} else {
			badge = st.green(e.Status)
		}
		fmt.Fprintf(w, "%s  %s  (%s, updated %s)\n  %s\n  → %s\n  %s\n\n",
			st.bold(st.cyan(e.ID)),
			st.dim("["+e.Project+"]"),
			badge,
			e.UpdatedOn,
			e.Title,
			*e.Todo,
			st.dim(e.RelPath),
		)
	}
	if count == 0 {
		fmt.Fprintln(w, st.dim("No matching personal todos."))
	}
}

func RenderProjects(w io.Writer, projects []Project, includeArchived bool) {
	st := newStyler(w)
	for _, p := range projects {
		if p.Status == "archived" && !includeArchived {
			continue
		}
		pol := st.dim(p.Policy)
		if p.Policy == "client-restricted" {
			pol = st.yellow(p.Policy)
		}
		todoBadge := ""
		if p.ActiveTodos > 0 {
			todoBadge = fmt.Sprintf(" · %d todo(s)", p.ActiveTodos)
		}
		fmt.Fprintf(w, "• %-22s %-8s %-19s %s%s\n  %s\n",
			st.bold(p.ID),
			p.Status,
			pol,
			st.dim(p.Workspace),
			todoBadge,
			p.Summary,
		)
	}
}

func RenderCheck(w io.Writer, res CheckResult) {
	st := newStyler(w)
	if res.Valid {
		fmt.Fprintf(w, "%s %d projects, %d efforts (%d todos), %d files, %d links verified — 0 issues.\n",
			st.green("✓ Atlas check passed:"),
			res.ProjectCount,
			res.EffortCount,
			res.TodoCount,
			res.CheckedFiles,
			res.CheckedLinks,
		)
		return
	}
	fmt.Fprintf(w, "%s %d issue(s) found across %d files:\n", st.red("✗ Atlas check failed:"), len(res.Issues), res.CheckedFiles)
	for _, iss := range res.Issues {
		loc := iss.File
		if iss.Line > 0 {
			loc = fmt.Sprintf("%s:%d", iss.File, iss.Line)
		}
		fmt.Fprintf(w, "  - %s [%s]: %s\n", loc, iss.Rule, iss.Message)
	}
}

func RenderShowProject(w io.Writer, p Project, efforts []Effort) {
	st := newStyler(w)
	fmt.Fprintf(w, "%s (%s)\n", st.bold(p.Title), st.cyan(p.ID))
	fmt.Fprintf(w, "Status:    %s\nPolicy:    %s\nWorkspace: %s\nUpdated:   %s\nFile:      %s\n\n%s\n",
		p.Status, p.Policy, p.Workspace, p.UpdatedOn, p.Path, p.Summary)
	if len(efforts) > 0 {
		fmt.Fprintf(w, "\n%s\n", st.bold("Efforts:"))
		for _, e := range efforts {
			todoFlag := ""
			if e.HasTodo() && e.Status != "done" {
				todoFlag = " [TODO]"
			}
			fmt.Fprintf(w, "  • %-10s %-8s %s%s\n", st.cyan(e.ID), e.Status, e.Title, st.yellow(todoFlag))
		}
	}
}

func RenderShowEffort(w io.Writer, e Effort) {
	st := newStyler(w)
	fmt.Fprintf(w, "%s — %s\n", st.bold(st.cyan(e.ID)), st.bold(e.Title))
	fmt.Fprintf(w, "Project: %s  |  Status: %s  |  Updated: %s\nFile:    %s\n",
		e.Project, e.Status, e.UpdatedOn, e.Path)
	if e.HasTodo() {
		fmt.Fprintf(w, "Todo:    %s\n", *e.Todo)
	}
	if len(e.Threads) > 0 {
		fmt.Fprintf(w, "Threads: %s\n", strings.Join(e.Threads, ", "))
	}
	fmt.Fprintf(w, "\n%s\n", strings.TrimSpace(e.Body))
}
