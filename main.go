package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/mattn/go-sqlite3"
	"github.com/th3nolo/ai-brain/internal/engineering"
)

var version = "dev"

const usage = `ai-brain [-db path] [-listen 127.0.0.1:8080 | -socket path] [-ttl 24h] command
  research QUESTION           search with a token on stdin, optional -retrieval lexical|semantic|hybrid and -model NAME
  -socket PATH brain-mcp      expose read-only company research on stdio using WALLCHECK_TOKEN_FILE
  version                     print the release and embedded SQLite versions
  [-behavior] map [COMMIT]    export the service graph with optional behavioral evidence
  replay                      compare file selection across historical merges
  -socket PATH mcp            serve evidence and preview tools on stdio using WALLCHECK_TOKEN_FILE
  serve                       start the AI Brain API, optionally with -semantic-socket PATH
  reindex                     backfill live passage vectors with -semantic-socket PATH
  ask QUESTION                query the API with a token on stdin, optional -verified and one of -model NAME, -embed NAME or -match ID
  add ID EMAIL                create a user and print a new token
  add-admin ID EMAIL          create a policy administrator and print a new token
  rotate ID                   replace a token for an active account
  enable ID                   re-enable a disabled account with a new token
  disable ID                  invalidate token and drop incoming grants and teams
  team TEAM [ID ...]          atomically replace all members of a team`

func main() {
	syscall.Umask(0077)
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	file := flag.String("db", "state/wallcheck.db", "SQLite database")
	addr := flag.String("listen", "", "loopback address (default 127.0.0.1:8080)")
	socket := flag.String("socket", "", "absolute path to a Unix socket")
	ttl := flag.Duration("ttl", defaultTTL, "token lifetime, 1m to 720h")
	semanticSocket := flag.String("semantic-socket", "", "absolute path to a trusted local embedding socket for serve or reindex")
	mode := flag.String("retrieval", "", "research mode (lexical, semantic, hybrid)")
	behavior := flag.Bool("behavior", false, "include test and guard evidence in map")
	strict := flag.Bool("verified", false, "require live inventory or recently reconciled worklog")
	model := flag.String("model", "", "local Ollama model for research, ask or replay")
	encoder := flag.String("embed", "", "rank authorized plans with a local Ollama encoder")
	match := flag.String("match", "", "confirm an embedding suggestion for this question")
	flag.Usage = func() { fmt.Fprintln(os.Stderr, usage) }
	flag.Parse()
	if flag.NArg() == 0 {
		return errors.New(usage)
	}
	command := flag.Arg(0)
	if *mode != "" && (command != "research" || (*mode != "lexical" && *mode != "semantic" && *mode != "hybrid")) {
		return errors.New("use -retrieval lexical, semantic or hybrid with research")
	}
	var encode embedFunc
	if *semanticSocket != "" {
		if !filepath.IsAbs(*semanticSocket) || (command != "serve" && command != "reindex") {
			return errors.New("use an absolute -semantic-socket with serve or reindex")
		}
		encode = socketEncoder(*semanticSocket)
	}
	if command == "reindex" && (encode == nil || flag.NArg() != 1) {
		return errors.New("reindex requires -semantic-socket PATH")
	}
	if *behavior && command != "map" {
		return errors.New("-behavior is only supported with map")
	}
	if (*encoder != "" || *match != "") && (command != "ask" || *model != "" || (*encoder != "" && *match != "")) {
		return errors.New("use one of -embed, -match or -model with ask")
	}
	if *strict && command != "ask" {
		return errors.New("-verified is only supported with ask")
	}
	if command == "mcp" || command == "brain-mcp" {
		if flag.NArg() != 1 || *addr != "" || *model != "" || !filepath.IsAbs(*socket) {
			return errors.New("mcp requires an absolute -socket path and no model or listener")
		}
		return runMCP(*socket, os.Getenv("WALLCHECK_TOKEN_FILE"), os.Stdin, os.Stdout, command == "brain-mcp")
	}
	if command == "replay" {
		if flag.NArg() != 1 || *addr != "" || *socket != "" {
			return errors.New(usage)
		}
		return engineering.Replay(os.Stdout, *model)
	}
	if command == "map" {
		if flag.NArg() > 2 || *model != "" || *addr != "" || *socket != "" {
			return errors.New(usage)
		}
		return engineering.ExportMap(os.Stdout, flag.Arg(1), *behavior)
	}
	if command == "version" && flag.NArg() == 1 {
		sqlite, _, _ := sqlite3.Version()
		name := "wallcheck"
		if filepath.Base(os.Args[0]) == "ai-brain" {
			name = "ai-brain"
		}
		fmt.Printf("%s %s (SQLite %s)\n", name, version, sqlite)
		return nil
	}
	if command == "serve" || command == "ask" || command == "research" {
		if *socket != "" && (*addr != "" || !filepath.IsAbs(*socket)) {
			return errors.New("use an absolute -socket path without -listen")
		}
		if *addr == "" {
			*addr = "127.0.0.1:8080"
		}
		endpoint, err := netip.ParseAddrPort(*addr)
		if err != nil || !endpoint.Addr().IsLoopback() || endpoint.Addr().Zone() != "" {
			return errors.New("a numeric loopback address is required")
		}
		if command == "ask" || command == "research" {
			if flag.NArg() != 2 {
				return errors.New(usage)
			}
			return ask(endpoint.String(), *socket, *model, *encoder, *match, *mode, flag.Arg(1), *strict, command == "research")
		}
		if flag.NArg() != 1 {
			return errors.New(usage)
		}
	}
	if command != "serve" && (*socket != "" || *addr != "") {
		return errors.New(usage)
	}
	switch command {
	case "serve", "reindex", "add", "add-admin", "rotate", "enable", "disable", "team":
	default:
		return errors.New(usage)
	}
	if *model != "" {
		return errors.New("-model is only supported with research, ask or replay")
	}
	db, err := openDB(*file)
	if err != nil {
		return err
	}
	defer db.Close()
	if command == "reindex" {
		return backfill(db, encode)
	}
	if flag.Arg(0) != "serve" {
		token, err := manage(db, flag.Args(), *ttl)
		if err == nil && token != "" {
			_, err = fmt.Println(token)
		}
		return err
	}
	listener, err := listen(*addr, *socket)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: apiWithEncoder(db, encode), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	log.Printf("listening on %s", listener.Addr())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return server.Shutdown(drain)
	}
}

// Only the service user can create or replace entries in the socket directory.
// Refuse stale paths instead of unlinking a possibly active listener.
func listen(addr, socket string) (net.Listener, error) {
	if socket == "" {
		return net.Listen("tcp", addr)
	}
	dir, err := os.Lstat(filepath.Dir(socket))
	if err != nil {
		return nil, err
	}
	if !dir.IsDir() || (dir.Mode().Perm() != 0700 && dir.Mode().Perm() != 0750) || dir.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, errors.New("socket directory must be owned by this user with mode 0700 or 0750")
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		return nil, err
	}
	if err = os.Chmod(socket, 0660); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}
