// Package recovery keeps track of what an install run wrote into the
// installation root, so that a run failing after that point can name every
// file and print the one command that returns the root to its state before
// the run (issue #451).
package recovery

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// entry is one file the run wrote.
type entry struct {
	path string
	// backedUp means the previous content was copied into the backup
	// directory first, so resetting restores it instead of deleting the file.
	backedUp bool
}

// Journal records the files a run writes. The zero value is not usable; set
// Root and ComposeFile.
type Journal struct {
	// Root is the installation root.
	Root string
	// ComposeFile is the compose.prod.yaml under Root.
	ComposeFile string
	// Fresh means the root held no .env before this run: no installation
	// existed, so a reset may also remove the containers and volumes the run
	// created. Otherwise a reset only restores the previous files.
	Fresh bool
	// BackupDir holds the previous copies of the files the run overwrote.
	BackupDir string
	// Stat is os.Stat unless a test replaces it.
	Stat func(string) (fs.FileInfo, error)

	entries []entry
	watched []string
}

// Wrote records a file the run wrote, and whether its previous content was
// backed up into BackupDir first.
func (j *Journal) Wrote(path string, backedUp bool) {
	j.entries = append(j.entries, entry{path: path, backedUp: backedUp})
}

// Watch records a file the stack itself may create later in the run (the
// Zitadel bootstrap PAT, the provisioning machine key). It is reported only
// if it exists when the run fails, and only for a fresh install, where it
// belongs to nothing but this run.
func (j *Journal) Watch(path string) {
	if j.Fresh {
		j.watched = append(j.watched, path)
	}
}

// Written returns every recorded file, plus every watched file that exists.
func (j *Journal) Written() []string {
	out := make([]string, 0, len(j.entries)+len(j.watched))
	for _, e := range j.entries {
		out = append(out, e.path)
	}
	stat := j.Stat
	if stat == nil {
		stat = os.Stat
	}
	for _, path := range j.watched {
		if _, err := stat(path); err == nil {
			out = append(out, path)
		}
	}
	return out
}

// ResetCommand returns one shell command that undoes the run: it restores
// every backed-up file, deletes every new one and, for a fresh install,
// first removes the containers and volumes the run started. It is empty
// when the run wrote nothing.
func (j *Journal) ResetCommand() string {
	written := j.Written()
	if len(written) == 0 {
		return ""
	}
	backedUp := map[string]bool{}
	for _, e := range j.entries {
		backedUp[e.path] = e.backedUp
	}

	steps := []string{"cd " + quote(j.Root)}
	if j.Fresh {
		steps = append(steps, "docker compose -f "+quote(j.rel(j.ComposeFile))+" down -v --remove-orphans")
	}
	var remove []string
	for _, path := range written {
		rel := j.rel(path)
		if backedUp[path] {
			backup := j.rel(filepath.Join(j.BackupDir, rel))
			steps = append(steps, "cp -p "+quote(backup)+" "+quote(rel))
			continue
		}
		remove = append(remove, quote(rel))
	}
	if len(remove) > 0 {
		steps = append(steps, "rm -f -- "+strings.Join(remove, " "))
	}
	return strings.Join(steps, " && ")
}

// Report tells the operator which files the failed run left behind and how
// to reset them. It prints nothing when the run wrote nothing.
func (j *Journal) Report(w io.Writer) {
	command := j.ResetCommand()
	if command == "" {
		return
	}
	fmt.Fprintf(w, "\nThis run wrote these files into %s:\n", j.Root)
	for _, path := range j.Written() {
		fmt.Fprintf(w, "  - %s\n", j.rel(path))
	}
	if j.Fresh {
		fmt.Fprintln(w, "To return to a clean installation root (this also removes the containers and volumes the run created):")
	} else {
		fmt.Fprintln(w, "To restore the configuration from before this run:")
	}
	fmt.Fprintf(w, "  %s\n", command)
	fmt.Fprintln(w, "Or fix the problem above and run alfheim-setup again; it reuses these files and their secrets.")
}

// rel renders path relative to Root when it lies inside it.
func (j *Journal) rel(path string) string {
	rel, err := filepath.Rel(j.Root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return path
	}
	return rel
}

// quote renders a shell word safely.
func quote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
