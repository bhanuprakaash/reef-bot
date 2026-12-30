// Package artifacts is what a bot makes for the owner: a flat folder of files under the bot's
// folder in the home, kept in a git repo of its own, one commit per change, never pushed. A file's
// name is its file name. The bot changes them with Claude Code's Read, Edit, Write and Glob, which
// the gate allows only inside the folder (gate.go); a job adds new ones or updates one in place, and
// the owner deletes one.
package artifacts

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"reefbot/api"
)

// ErrNoArtifact is returned for a name that is not one of the bot's artifacts, or a version that is
// not one of its changes.
var ErrNoArtifact = errors.New("no such artifact")

// ErrNotCommitted is returned (wrapped) by Add when git failed after the file was written: the file
// is in the folder but not in its History.
var ErrNotCommitted = errors.New("not committed")

// ErrTooBig is returned by Add for content of more than MaxFile bytes.
var ErrTooBig = errors.New("file over 25 MB")

// MaxFile is the most a file a job adds may hold, in bytes.
const MaxFile = 25 << 20

const (
	_gitLimit = 30 * time.Second
	_gitGrace = 5 * time.Second
)

// _removed is the start of the commit message of an artifact the owner deleted: "owner: Removed <name>".
const _removed = "owner: Removed "

// _job is the start of the commit message of a file a job made: "job <id>: Added <name>".
var _job = regexp.MustCompile(`^job (\S+): `)

// Artifacts is the artifacts under one home. Reefd is the only writer: each bot's folder has a mutex
// for its changes, and its list of commits is kept until the next change.
type Artifacts struct {
	home    string
	mu      sync.Mutex // guards folders
	folders map[int64]*folder
}

// folder is what is kept for one bot's folder.
type folder struct {
	change sync.Mutex // one change of the folder at a time

	mu      sync.Mutex // guards the rest
	gen     int        // bumped by each change
	cached  bool
	commits []commit // the folder's history, when cached
}

// New returns the artifacts under home.
func New(home string) *Artifacts {
	return &Artifacts{home: home, folders: map[int64]*folder{}}
}

func (a *Artifacts) folder(botID int64) *folder {
	a.mu.Lock()
	defer a.mu.Unlock()
	f, ok := a.folders[botID]
	if !ok {
		f = &folder{}
		a.folders[botID] = f
	}
	return f
}

// changed drops the cached history; a change calls it when it is done.
func (f *folder) changed() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gen++
	f.cached, f.commits = false, nil
}

// history is the folder's commits, newest first, from the cache when no change has come since it was
// read.
func (a *Artifacts) history(botID int64) ([]commit, error) {
	f := a.folder(botID)
	f.mu.Lock()
	cached, gen := f.commits, f.gen
	fresh := f.cached
	f.mu.Unlock()
	if fresh {
		return cached, nil
	}
	commits, err := a.log(context.Background(), a.Dir(botID))
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	if f.gen == gen { // a change during the read leaves what it read stale
		f.cached, f.commits = true, commits
	}
	f.mu.Unlock()
	return commits, nil
}

// Change is one commit of the bot's: Added when the file was new, else updated. Name is "" when the
// file was already as committed.
type Change struct {
	Name  string
	Added bool
}

// NotSaved is the folder, beside the bot's artifacts folder in home, of the files its jobs left that
// are no artifacts.
func NotSaved(home string, botID int64) string {
	return filepath.Join(home, "bots", strconv.FormatInt(botID, 10), "not-saved")
}

// Dir is the bot's artifacts folder.
func (a *Artifacts) Dir(botID int64) string {
	return filepath.Join(a.home, "bots", strconv.FormatInt(botID, 10), "artifacts")
}

// Ensure makes the bot's folder and its git repo when it has none.
func (a *Artifacts) Ensure(botID int64) error {
	f := a.folder(botID)
	f.change.Lock()
	defer f.change.Unlock()
	return a.ensure(context.Background(), a.Dir(botID))
}

// List is the bot's artifacts, the one changed last first.
func (a *Artifacts) List(botID int64) ([]api.Artifact, error) {
	dir := a.Dir(botID)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []api.Artifact{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list artifacts: %w", err)
	}
	files := map[string]fs.FileInfo{}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && !hidden(e.Name()) {
			files[e.Name()] = info
		}
	}
	commits, err := a.history(botID)
	if err != nil {
		return nil, err
	}
	out := make([]api.Artifact, 0, len(files))
	at := map[string]int{}
	ended := map[string]bool{} // names whose removal commit was seen: their older commits don't count
	// newest first, so a file's first sight is its last change
	for _, c := range commits {
		for _, name := range c.files {
			if ended[name] {
				continue
			}
			if c.subject == _removed+name {
				ended[name] = true
				continue
			}
			info, ok := files[name]
			if !ok {
				continue
			}
			i, seen := at[name]
			if !seen {
				i = len(out)
				at[name] = i
				out = append(out, api.Artifact{Name: name, Kind: Kind(name), Size: info.Size(), Updated: c.at})
			}
			out[i].Created = c.at // the last sight is the first commit since the removal
			if out[i].Job == "" {
				out[i].Job = jobOf(c.subject)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) { // not committed yet: by the file's own time
		if _, ok := at[name]; !ok {
			ms := files[name].ModTime().UnixMilli()
			out = append(out, api.Artifact{
				Name: name, Kind: Kind(name), Size: files[name].Size(), Created: ms, Updated: ms})
		}
	}
	slices.SortStableFunc(out, func(x, y api.Artifact) int { return cmp.Compare(y.Updated, x.Updated) })
	return out, nil
}

// Detail is one artifact with its path and its changes since it was last deleted, newest first.
// ErrNoArtifact for no such file.
func (a *Artifacts) Detail(botID int64, name string) (api.ArtifactDetail, error) {
	dir := a.Dir(botID)
	info, err := a.file(dir, name)
	if err != nil {
		return api.ArtifactDetail{}, err
	}
	commits, err := a.span(context.Background(), dir, name)
	if err != nil {
		return api.ArtifactDetail{}, err
	}
	d := api.ArtifactDetail{
		Name: name, Kind: Kind(name), Size: info.Size(), Path: filepath.Join(dir, name),
		History: make([]api.ArtifactVersion, 0, len(commits)),
	}
	for _, c := range commits {
		change := strings.TrimPrefix(_job.ReplaceAllString(c.subject, ""), "bot: ")
		if edit, ok := strings.CutPrefix(change, "owner: "); ok { // "Added <name>" or "Updated <name>"
			change = "You " + strings.ToLower(edit[:1]) + edit[1:]
		}
		d.History = append(d.History, api.ArtifactVersion{Version: c.sha, At: c.at, Change: change})
	}
	if n := len(d.History); n > 0 {
		d.Updated, d.Created = d.History[0].At, d.History[n-1].At
		d.Job = jobIn(commits)
	} else {
		d.Created, d.Updated = info.ModTime().UnixMilli(), info.ModTime().UnixMilli()
	}
	return d, nil
}

// _peek is how many of a file's first bytes Peek reads: more than its card has room for.
const _peek = 2 << 10

// Peek is the start of a markdown, CSV or plain text artifact as it is now, in whole lines unless its first is
// longer than _peek; "" for any other kind, and when it is no text or can't be read, for a card
// without one beats a list that fails.
func (a *Artifacts) Peek(botID int64, name string) string {
	if k := Kind(name); k != "markdown" && k != "csv" && !plain(name) {
		return ""
	}
	dir := a.Dir(botID)
	if _, err := a.file(dir, name); err != nil {
		return ""
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	head, err := io.ReadAll(io.LimitReader(f, _peek+1))
	if err != nil {
		return ""
	}
	if len(head) > _peek {
		head = head[:_peek]
		if end := bytes.LastIndexByte(head, '\n'); end >= 0 {
			head = head[:end]
		}
		// The cut can fall inside a character of up to four bytes.
		for i := 1; i < utf8.UTFMax && !utf8.Valid(head); i++ {
			head = head[:len(head)-1]
		}
	}
	if !utf8.Valid(head) || bytes.IndexByte(head, 0) >= 0 {
		return ""
	}
	return strings.TrimSpace(string(head))
}

// Content is the artifact's bytes as they are now, or as the change version made them. ErrNoArtifact
// for no such file, or a version that is not one of its changes since it was last deleted.
func (a *Artifacts) Content(botID int64, name, version string) ([]byte, error) {
	dir := a.Dir(botID)
	if _, err := a.file(dir, name); err != nil {
		return nil, err
	}
	if version == "" {
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("read artifact: %w", err)
		}
		return body, nil
	}
	commits, err := a.span(context.Background(), dir, name)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(commits, func(c commit) bool { return c.sha == version }) {
		return nil, ErrNoArtifact
	}
	return a.git(context.Background(), dir, "show", version+":"+name)
}

// Commit commits the file at path, which the gate allowed a Write or Edit of, with the message
// "bot: Added <name>" or "bot: Updated <name>".
func (a *Artifacts) Commit(ctx context.Context, botID int64, path string) (Change, error) {
	f := a.folder(botID)
	f.change.Lock()
	defer f.change.Unlock()
	defer f.changed()
	name, ok := a.target(botID, path)
	if !ok || name == "" {
		return Change{}, ErrNoArtifact
	}
	dir := a.Dir(botID)
	if err := a.ensure(ctx, dir); err != nil {
		return Change{}, err
	}
	verb, err := a.commitFile(ctx, dir, name, "bot: ")
	if err != nil || verb == "" {
		return Change{}, err
	}
	return Change{Name: name, Added: verb == "Added"}, nil
}

// commitFile commits the file name, which is in the folder, with the message "<by><verb> <name>", verb
// being Added when the name is not in the index, else Updated. verb is "" when the file is as committed.
// A failure leaves the file unstaged.
func (a *Artifacts) commitFile(ctx context.Context, dir, name, by string) (verb string, err error) {
	verb = "Updated"
	if _, err := a.git(ctx, dir, "ls-files", "--error-unmatch", "--", name); err != nil {
		if !exited(err) {
			return "", err
		}
		verb = "Added"
	}
	if _, err := a.git(ctx, dir, "add", "--", name); err != nil {
		return "", err
	}
	unstage := func() { _, _ = a.git(context.WithoutCancel(ctx), dir, "reset", "-q", "--", name) }
	if _, err := a.git(ctx, dir, "diff", "--cached", "--quiet", "--", name); err == nil {
		return "", nil
	} else if !exited(err) {
		unstage()
		return "", err
	}
	if _, err := a.git(ctx, dir, "commit", "-q", "-m", by+verb+" "+name, "--", name); err != nil {
		unstage()
		return "", err
	}
	return verb, nil
}

// Add writes content as the bot's artifact name and commits it as "job <job>: Added <name>", or
// "job <job>: Updated <name>" when the artifact is there: the new bytes replace the file, so its History
// gains a version and no copy is made. The name is made safe (SafeName) and is the name the folder
// already has for it in another case. Content already as committed makes no commit. What the file
// there holds beyond its last commit is committed first (commitEdit). It returns the name it used. A
// failure to copy, or of that first commit, leaves the folder's files as they were; a failure of git
// after that leaves the new file in the folder and returns an error that wraps ErrNotCommitted.
func (a *Artifacts) Add(botID int64, job, name string, content io.Reader) (string, error) {
	fold := a.folder(botID)
	fold.change.Lock()
	defer fold.change.Unlock()
	defer fold.changed()
	ctx := context.Background()
	dir := a.Dir(botID)
	if err := a.ensure(ctx, dir); err != nil {
		return "", err
	}
	name = realName(dir, SafeName(name))
	f, err := os.CreateTemp(dir, ".add-*")
	if err != nil {
		return "", fmt.Errorf("add artifact: %w", err)
	}
	tmp := f.Name()
	n, err := io.Copy(f, io.LimitReader(content, MaxFile+1))
	if err == nil && n > MaxFile {
		err = ErrTooBig
	}
	if err = errors.Join(err, f.Close()); err == nil {
		err = a.commitEdit(ctx, dir, name, tmp)
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("add artifact: %w", err)
	}
	if _, err := a.commitFile(ctx, dir, name, "job "+job+": "); err != nil {
		a.track(dir, name, true)
		return name, fmt.Errorf("add artifact: %w: %w", ErrNotCommitted, err)
	}
	a.track(dir, name, false)
	return name, nil
}

// commitEdit commits what the file name holds beyond its last commit, before the bytes of tmp replace
// it: the owner's edit, as "owner: Updated <name>" or "owner: Added <name>", or, for a name on the
// uncommitted list, a job's text, with no "owner: ". It does nothing when there is no such file, or it
// holds the same bytes: the job's own commit must take those, or MadeByJob would not count them as a
// job's.
func (a *Artifacts) commitEdit(ctx context.Context, dir, name, tmp string) error {
	if _, err := a.file(dir, name); err != nil || !a.differs(ctx, dir, name) {
		return nil
	}
	old, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return fmt.Errorf("read what is there: %w", err)
	}
	if body, err := os.ReadFile(tmp); err == nil && bytes.Equal(old, body) {
		return nil
	}
	by := "owner: "
	if a.uncommitted(dir, name) {
		by = ""
	}
	_, err = a.commitFile(ctx, dir, name, by)
	return err
}

// differs is whether the file name is not as last committed, true also when git can't tell.
func (a *Artifacts) differs(ctx context.Context, dir, name string) bool {
	out, err := a.git(ctx, dir, "status", "--porcelain", "--", name)
	return err != nil || len(out) > 0
}

// _uncommitted is the file in the repo's .git folder, out of the bot's reach, that lists the names a
// job added whose commit failed, a name a line.
const _uncommitted = "reef-uncommitted"

// track lists name as a job's uncommitted file, or drops it from the list. A failure to write the list
// is ignored.
func (a *Artifacts) track(dir, name string, on bool) {
	if a.uncommitted(dir, name) == on {
		return
	}
	path := filepath.Join(dir, ".git", _uncommitted)
	body, _ := os.ReadFile(path)
	names := slices.DeleteFunc(strings.Split(string(body), "\n"), func(n string) bool { return n == "" || n == name })
	if on {
		names = append(names, name)
	}
	_ = os.WriteFile(path, []byte(strings.Join(append(names, ""), "\n")), 0o600)
}

// uncommitted is whether name is on the list.
func (a *Artifacts) uncommitted(dir, name string) bool {
	body, _ := os.ReadFile(filepath.Join(dir, ".git", _uncommitted))
	return slices.Contains(strings.Split(string(body), "\n"), name)
}

// MadeByJob is whether path is an artifact of the bot's that counts as a job's: a job committed it
// since it was last deleted, a job added it and the commit failed (a bot's commit over it doesn't
// clear that: a later job Add or a Delete does), or its file differs from its last commit. It is true
// when that can't be told (git fails, the file has no commit): a read then sets the outside-read flag.
func (a *Artifacts) MadeByJob(botID int64, path string) bool {
	name, ok := a.target(botID, path)
	if !ok || name == "" {
		return true
	}
	dir := a.Dir(botID)
	if a.uncommitted(dir, name) {
		return true
	}
	commits, err := a.span(context.Background(), dir, name)
	if err != nil || len(commits) == 0 || jobIn(commits) != "" {
		return true
	}
	return a.differs(context.Background(), dir, name)
}

// Delete removes the artifact name with a commit "owner: Removed <name>", or just the file when it
// was never committed. ErrNoArtifact for no such file.
func (a *Artifacts) Delete(botID int64, name string) error {
	f := a.folder(botID)
	f.change.Lock()
	defer f.change.Unlock()
	defer f.changed()
	dir := a.Dir(botID)
	if _, err := a.file(dir, name); err != nil {
		return err
	}
	name = realName(dir, name)
	ctx := context.Background()
	if _, err := a.git(ctx, dir, "ls-files", "--error-unmatch", "--", name); err != nil {
		if !exited(err) {
			return err
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("delete artifact: %w", err)
		}
		a.track(dir, name, false)
		return nil
	}
	if _, err := a.git(ctx, dir, "rm", "-q", "-f", "--", name); err != nil {
		return err
	}
	if _, err := a.git(ctx, dir, "commit", "-q", "-m", _removed+name, "--", name); err != nil {
		return err
	}
	a.track(dir, name, false)
	return nil
}

// Retire moves the bot's artifacts folder to deleted/<id>-<time>-artifacts/ in the home, with a
// number after it when that name is taken. The bot's NotSaved folder goes into it first, the
// artifacts folder being made when there is none. It does nothing when the bot has neither.
func (a *Artifacts) Retire(botID int64, at time.Time) error {
	f := a.folder(botID)
	f.change.Lock()
	defer f.change.Unlock()
	defer f.changed()
	src, left := a.Dir(botID), NotSaved(a.home, botID)
	if _, err := os.Stat(left); err == nil {
		if err := os.MkdirAll(src, 0o700); err != nil {
			return fmt.Errorf("create artifacts folder: %w", err)
		}
		// No artifact has this name: SafeName allows no parenthesis.
		if err := os.Rename(left, filepath.Join(src, "(not saved)")); err != nil {
			return fmt.Errorf("move files not saved: %w", err)
		}
	}
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("find bot artifacts: %w", err)
	}
	name := fmt.Sprintf("%d-%s-artifacts", botID, at.UTC().Format("20060102T150405Z"))
	dst := filepath.Join(a.home, "deleted", name)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return fmt.Errorf("create deleted folder: %w", err)
	}
	for n := 2; ; n++ {
		if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return fmt.Errorf("find deleted folder: %w", err)
		}
		dst = filepath.Join(a.home, "deleted", name+"-"+strconv.Itoa(n))
	}
	if err := os.Rename(src, dst); err != nil {
		return fmt.Errorf("move bot artifacts: %w", err)
	}
	_ = os.Remove(filepath.Dir(src))
	return nil
}

// Block is the `<artifacts>` block of a run's first message, with its leading newline: the folder,
// the newest names, and what to do with a big or visual one. coding and web are whether the bot's
// Coding and Web are on, which say what a job of its can make.
func (a *Artifacts) Block(owner string, botID int64, coding, web bool) (string, error) {
	if err := a.Ensure(botID); err != nil {
		return "", err
	}
	all, err := a.List(botID)
	if err != nil {
		return "", err
	}
	var names []string
	for _, art := range all[:min(len(all), _listed)] {
		names = append(names, art.Name)
	}
	limit := "never use them to look for a repo, a file or data elsewhere: a job can."
	var rule string
	switch {
	case coding:
		rule = "Hand to a job (start) a page whose facts are in a repo or that needs its own code (sliders, a " +
			"game), PDFs, spreadsheets, long reports and full rewrites, and its brief asks it for the finished " +
			"file: you can't write .html or .svg yourself. Edit small text artifacts yourself."
	case web:
		rule = "A research job writes a long report and nothing else: no page, PDF or spreadsheet. Make small " +
			"text artifacts yourself, and say so for what neither of you can make."
	default:
		limit = "never use them to look for anything elsewhere."
		rule = "Make small text artifacts yourself; you can't start a job, so say so for anything bigger."
	}
	newest := ""
	if len(names) > 0 {
		newest = "\nNewest first: " + strings.Join(names, ", ")
	}
	if len(all) > _listed {
		newest += "; " + strconv.Itoa(len(all)-_listed) + " older ones are not listed: Glob the folder for them."
	}
	return "\n<artifacts>\nThe files you made for " + owner + ", in " + a.Dir(botID) + ". Read, Edit, Write " +
		"and Glob work in that folder only, up to 8 KB a Write or Edit; " + limit + " " +
		strings.ReplaceAll(ViewText, "{owner}", owner) + " " + rule +
		" You can't delete an artifact: " + owner + " deletes it from its page in Reef." + newest +
		"\n</artifacts>", nil
}

// _listed is how many artifact names <artifacts> lists.
const _listed = 20

// Kind is what the file's extension says it is.
func Kind(name string) string {
	if strings.HasSuffix(strings.ToLower(name), ".view.json") {
		return "view"
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown":
		return "markdown"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return "image"
	case ".svg":
		return "svg"
	case ".csv":
		return "csv"
	case ".pdf":
		return "pdf"
	case ".html", ".htm":
		return "html"
	}
	return "file"
}

func plain(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".txt", ".text", ".log":
		return true
	}
	return false
}

// ContentType is the Content-Type an artifact of this kind is served with, by its extension for an
// image.
func ContentType(name string) string {
	switch ext := strings.ToLower(filepath.Ext(name)); Kind(name) {
	case "markdown":
		return "text/markdown; charset=utf-8"
	case "image":
		return map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
			".gif": "image/gif", ".webp": "image/webp"}[ext]
	case "svg":
		return "image/svg+xml"
	case "csv":
		return "text/csv; charset=utf-8"
	case "pdf":
		return "application/pdf"
	case "html":
		return "text/html; charset=utf-8"
	case "view":
		return "application/json"
	}
	return "application/octet-stream"
}

// commit is one commit of the folder, with the files it changed.
type commit struct {
	sha     string
	at      int64 // unix ms
	subject string
	files   []string
}

// log is the folder's commits, newest first, limited to the files named.
func (a *Artifacts) log(ctx context.Context, dir string, files ...string) ([]commit, error) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return nil, nil // never written to: no repo yet, and nothing committed
	}
	args := append([]string{"log", "-z", "--format=%x01%H%x00%ct%x00%s", "--name-only"}, "--")
	out, err := a.git(ctx, dir, append(args, files...)...)
	if err != nil {
		if _, headErr := a.git(ctx, dir, "rev-parse", "-q", "--verify", "HEAD"); exited(headErr) {
			return nil, nil // the repo has no commit yet
		}
		return nil, err
	}
	var commits []commit
	for rec := range strings.SplitSeq(string(out), "\x01") {
		fields := strings.Split(rec, "\x00")
		if len(fields) < 3 {
			continue
		}
		secs, _ := strconv.ParseInt(fields[1], 10, 64)
		c := commit{sha: fields[0], at: secs * 1000, subject: fields[2]}
		for _, f := range fields[3:] {
			if f = strings.TrimPrefix(f, "\n"); f != "" {
				c.files = append(c.files, f)
			}
		}
		commits = append(commits, c)
	}
	return commits, nil
}

// span is the commits of name since it was last deleted, newest first: those newer than its newest
// "owner: Removed" commit. Its provenance and its History are read from these alone.
func (a *Artifacts) span(ctx context.Context, dir, name string) ([]commit, error) {
	commits, err := a.log(ctx, dir, name)
	if i := slices.IndexFunc(commits, func(c commit) bool { return c.subject == _removed+name }); i >= 0 {
		commits = commits[:i]
	}
	return commits, err
}

// jobIn is the id of the job that made the newest of commits by a job, "" when none did.
func jobIn(commits []commit) string {
	for _, c := range commits {
		if id := jobOf(c.subject); id != "" {
			return id
		}
	}
	return ""
}

// file is the info of the artifact name, ErrNoArtifact when the folder has no such regular file.
func (a *Artifacts) file(dir, name string) (fs.FileInfo, error) {
	if name == "" || name != filepath.Base(name) || hidden(name) {
		return nil, ErrNoArtifact
	}
	info, err := os.Lstat(filepath.Join(dir, name))
	if err != nil || !info.Mode().IsRegular() {
		return nil, ErrNoArtifact
	}
	return info, nil
}

// ensure makes the folder and its repo; mu is held.
func (a *Artifacts) ensure(ctx context.Context, dir string) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create artifacts folder: %w", err)
	}
	_, err := a.git(ctx, dir, "init", "-q")
	return err
}

// git runs git in dir as Reef, with no hooks, no signing and none of the owner's git settings, and
// every path read as written, not as a pattern, and returns its output. It ends with ctx, and at
// _gitLimit: git is asked to stop first, so it removes its lock files, and is killed after _gitGrace.
func (a *Artifacts) git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, _gitLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "user.name=Reef",
		"-c", "user.email=reef@localhost", "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false",
		"-c", "core.fsmonitor=false", "-c", "core.excludesFile=/dev/null"}, args...)...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = _gitGrace
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_LITERAL_PATHSPECS=1")
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out, nil
}

// exited is whether err is git ending with a status, not failing to run or being ended by a signal.
func exited(err error) bool {
	var ee *exec.ExitError
	return errors.As(err, &ee) && ee.ExitCode() >= 0
}

// hidden is a name git or the owner keeps to themselves: a dotfile.
func hidden(name string) bool { return strings.HasPrefix(name, ".") }

// jobOf is the id of the job a commit subject says made the file, "" for the bot's.
func jobOf(subject string) string {
	if m := _job.FindStringSubmatch(subject); m != nil {
		return m[1]
	}
	return ""
}
