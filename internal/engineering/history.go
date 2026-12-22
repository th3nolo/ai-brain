// Package engineering builds developer artifacts solely from committed source.
package engineering

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var (
	revision   = regexp.MustCompile("^[0-9a-f]{40}$")
	production = regexp.MustCompile("^[a-z][a-z0-9_]*[.](go|sql)$")
	guide      = regexp.MustCompile("^guidance/[a-z][a-z0-9_-]*[.](md|json)$")
)

func candidate(path string) bool {
	return production.MatchString(path) && !strings.HasSuffix(path, "_test.go")
}

// Run in the repository root. Never check out, compile or invoke historical code.
// Disable lazy fetch even in a partial clone. Limit both output and wall time.
func git(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-replace-objects", "--no-lazy-fetch"}, args...)...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = cmd.Start(); err != nil {
		return "", err
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(pipe, limit+1))
	if err != nil || len(data) > limit {
		cancel()
		_ = cmd.Wait()
		return "", errors.New("cannot read bounded git output")
	}
	if err = cmd.Wait(); err != nil {
		return "", fmt.Errorf("git %s failed, run from a complete AI Brain checkout: %w", args[0], err)
	}
	return string(data), nil
}

func snapshot(sha string) (graph, error) {
	return snapshotWithEvidence(sha, false)
}

func snapshotWithEvidence(sha string, evidence bool) (graph, error) {
	if !revision.MatchString(sha) {
		return graph{}, errors.New("expected full lowercase Git commit ID")
	}
	kind, err := git("cat-file", "-t", sha)
	if err != nil {
		return graph{}, err
	}
	if kind != "commit\n" {
		return graph{}, errors.New("expected commit, not a tree or tag")
	}
	listing, err := git("ls-tree", "-rz", sha)
	if err != nil {
		return graph{}, err
	}
	files := map[string]string{}
	size := 0
	for _, entry := range strings.Split(listing, "\x00") {
		info, path, ok := strings.Cut(entry, "\t")
		if !ok || (!candidate(path) && !(evidence && production.MatchString(path) && strings.HasSuffix(path, "_test.go")) && !guide.MatchString(path) && path != "go.mod") {
			continue
		}
		fields := strings.Fields(info)
		if len(fields) != 3 || fields[0] != "100644" || fields[1] != "blob" || !revision.MatchString(fields[2]) {
			return graph{}, errors.New("expected regular source blobs")
		}
		if len(files) >= 256 {
			return graph{}, errors.New("source count exceeds limit")
		}
		// Only the fact of embedding is relevant.
		if guide.MatchString(path) {
			files[path] = ""
			continue
		}
		b, err := git("cat-file", "blob", fields[2])
		if err != nil {
			return graph{}, err
		}
		size += len(b)
		if size > 8<<20 {
			return graph{}, errors.New("source size exceeds limit")
		}
		files[path] = b
	}
	// Historical snapshots predate the repository and Go module rename.
	module, _, _ := strings.Cut(files["go.mod"], "\n")
	if (module != "module github.com/th3nolo/ai-brain" && module != "module github.com/th3nolo/ethical-walls-poc") || files["http.go"] == "" {
		return graph{}, errors.New("expected AI Brain service at repository root")
	}
	delete(files, "go.mod")
	g, err := index(files)
	if err != nil || !evidence {
		return g, err
	}
	g.Behavior, err = behavioralIndex(sha, files, g.Links...)
	return g, err
}

func parent(merge string) (string, error) {
	if !revision.MatchString(merge) {
		return "", errors.New("invalid merge ID")
	}
	line, err := git("rev-list", "--parents", "-n", "1", merge)
	if err != nil {
		return "", err
	}
	p := strings.Fields(line)
	if len(p) != 3 || p[0] != merge || !revision.MatchString(p[1]) {
		return "", errors.New("expected a two-parent merge in full history")
	}
	return p[1], nil
}

func changed(base, merge string) ([]string, error) {
	out, err := git("diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", base, merge, "--")
	if err != nil {
		return nil, err
	}
	return strings.Split(out, "\x00"), nil
}
