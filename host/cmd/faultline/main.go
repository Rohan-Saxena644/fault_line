package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"faultline/internal/evidence"
)

func runReport(args []string) error {
	const usage = "usage: faultline report -manifest manifest.json -events events.ndjson"
	flags := flag.NewFlagSet("report", flag.ContinueOnError)
	manifestPath := flags.String("manifest", "", "run manifest")
	eventsPath := flags.String("events", "", "raw run events in NDJSON form")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *manifestPath == "" || *eventsPath == "" || flags.NArg() != 0 {
		return errors.New(usage)
	}
	manifestFile, err := os.Open(*manifestPath)
	if err != nil {
		return err
	}
	defer manifestFile.Close()
	manifest, err := evidence.ReadManifest(manifestFile)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}
	eventsFile, err := os.Open(*eventsPath)
	if err != nil {
		return err
	}
	defer eventsFile.Close()
	events, err := evidence.ReadEvents(eventsFile, manifest.RunID)
	var issues []string
	if err != nil {
		issues = append(issues, err.Error())
	}
	return printJSON(evidence.Analyze(manifest, events, issues...))
}

func printJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "replay":
			return replay(args[1:])
		case "report":
			return runReport(args[1:])
		case "check":
			return check(ctx, args[1:])
		case "run":
			return runLive(ctx, args[1:])
		case "accept":
			return accept(ctx, args[1:])
		case "serve":
			return serve(ctx, args[1:])
		}
	}
	return errors.New("usage: faultline check|run|accept|report|replay|serve [options]")
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
