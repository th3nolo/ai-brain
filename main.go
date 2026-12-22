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
	"syscall"
	"time"
)

const usage = `wallcheck [-db path] [-listen 127.0.0.1:8080] command
  serve                       start the loopback API
  ask QUESTION                query the API with a token on stdin, optional -model NAME
  add ID EMAIL                create a user and print a new token
  add-admin ID EMAIL          create a policy administrator and print a new token
  rotate ID                   replace a token and enable the user
  disable ID                  invalidate the token
  team TEAM [ID ...]          atomically replace all members of a team`

func main() {
	syscall.Umask(0077)
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	file := flag.String("db", "state/wallcheck.db", "SQLite database")
	addr := flag.String("listen", "127.0.0.1:8080", "loopback address")
	model := flag.String("model", "", "local Ollama planner for ask")
	flag.Usage = func() { fmt.Fprintln(os.Stderr, usage) }
	flag.Parse()
	if flag.NArg() == 0 {
		return errors.New(usage)
	}
	if flag.Arg(0) == "serve" || flag.Arg(0) == "ask" {
		endpoint, err := netip.ParseAddrPort(*addr)
		if err != nil || !endpoint.Addr().IsLoopback() || endpoint.Addr().Zone() != "" {
			return errors.New("a numeric loopback address is required")
		}
		if flag.Arg(0) == "ask" {
			if flag.NArg() != 2 {
				return errors.New(usage)
			}
			return ask(endpoint.String(), *model, flag.Arg(1))
		}
		if flag.NArg() != 1 {
			return errors.New(usage)
		}
	}
	if *model != "" {
		return errors.New("-model is only supported with ask")
	}
	db, err := openDB(*file)
	if err != nil {
		return err
	}
	defer db.Close()
	if flag.Arg(0) != "serve" {
		token, err := manage(db, flag.Args())
		if err == nil && token != "" {
			fmt.Println(token)
		}
		return err
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: api(db), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second,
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
