package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

const usage = `Usage:
  nodesub list    -config profiles.yaml
  nodesub convert -config profiles.yaml -profile NAME -target clash|surge
  nodesub serve   -config profiles.yaml -listen 127.0.0.1:18989
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		_, err := io.WriteString(out, usage)
		return err
	}
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(out)
	config := flags.String("config", "profiles.yaml", "profile configuration file")
	settingsFile := flags.String("settings", "", "saved settings file, defaults to <config>.settings.json")
	var profileName, target, listen *string
	switch command {
	case "list":
	case "convert":
		profileName = flags.String("profile", "", "profile name")
		target = flags.String("target", "clash", "clash or surge")
	case "serve":
		listen = flags.String("listen", "127.0.0.1:18989", "HTTP listen address")
	default:
		return fmt.Errorf("unknown command %q\n%s", command, usage)
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	app, err := loadApp(*config)
	if err != nil {
		return err
	}
	if *settingsFile != "" {
		app.settingsPath, err = filepath.Abs(*settingsFile)
		if err != nil {
			return err
		}
	}
	switch command {
	case "list":
		for _, name := range app.names() {
			if _, err := fmt.Fprintln(out, name); err != nil {
				return err
			}
		}
	case "convert":
		name := *profileName
		if name == "" && len(app.profiles) == 1 {
			name = app.names()[0]
		}
		result, err := app.render(ctx, name, *target)
		if err != nil {
			return err
		}
		if result.skippedNodes != 0 || result.skippedRules != 0 {
			slog.Warn("entries skipped during conversion", "nodes", result.skippedNodes, "rules", result.skippedRules)
		}
		_, err = out.Write(result.data)
		return err
	case "serve":
		if app.adminToken != "" && len(app.adminToken) < 24 {
			return errors.New("NODESUB_ADMIN_TOKEN must have at least 24 characters")
		}
		if _, err := app.readSettings(); err != nil {
			return err
		}
		for _, name := range app.names() {
			if len(app.profiles[name].token()) < 24 {
				return fmt.Errorf("profile %q needs a subscription token of at least 24 characters", name)
			}
		}
		return serve(ctx, *listen, app.handler())
	}
	return nil
}

func serve(ctx context.Context, listen string, handler http.Handler) error {
	server := &http.Server{
		Addr: listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: time.Minute, IdleTimeout: time.Minute,
	}
	stopped := make(chan error, 1)
	go func() { stopped <- server.ListenAndServe() }()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}
