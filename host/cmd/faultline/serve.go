package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"time"

	"faultline/internal/runner"
	"faultline/internal/workbench"
)

func serve(ctx context.Context, args []string) error {
	var options runner.Options
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	conn := runFlags(flags, &options)
	listen := flags.String("listen", "127.0.0.1:4310", "loopback HTTP address")
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	if conn.Destination == "" {
		return errors.New("provide the target with -ssh")
	}
	host, port, err := net.SplitHostPort(*listen)
	if err != nil || !workbench.IsLoopback(host) {
		return errors.New("listen address must be loopback, including a port")
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	if options.Revision == "" {
		options.Revision = collectRevision(ctx)
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	defer listener.Close()
	api := workbench.New(ctx, *conn, options)
	server := &http.Server{
		Handler: api.Handler(), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second,
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	fmt.Printf("FaultLine API listening at http://%s\n", listener.Addr())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return errors.Join(server.Shutdown(shutdown), api.Wait(shutdown))
	}
}
