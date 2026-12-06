package main

import (
	"fmt"
	"io"
	"os"

	"opensubsonic-mpd/client"
	"opensubsonic-mpd/mpd"
)

// RunArgs holds the validated command-line arguments passed to run().
type RunArgs struct {
	ServerURL string
	Username  string
	Password  string
	MPDPort   string
	Debug     bool
}

// Runner abstracts the client dependency so it can be mocked in tests.
type Runner interface {
	GetUser(username, password string) (*client.AuthResult, error)
}

// Run executes the core application logic and returns an error on failure.
// It authenticates, prints status, then blocks on the MPD server.
func Run(w io.Writer, args RunArgs) error {
	srv := client.New(args.ServerURL)
	if err := runAuth(w, args, srv); err != nil {
		return err
	}
	return runMPD(w, args)
}

// RunStdout is the production entry point — delegates to Run with os.Stdout.
func RunStdout(args RunArgs) error {
	return Run(os.Stdout, args)
}

// runAuth authenticates and prints status info. Tests call this directly.
func runAuth(w io.Writer, args RunArgs, runner Runner) error {
	result, err := runner.GetUser(args.Username, args.Password)
	if err != nil {
		return fmt.Errorf("authentication failed: %w", err)
	}

	fmt.Fprintf(w, "Authenticated as %s\n", result.User.Username)
	fmt.Fprintf(w, "Server: %s %s\n", result.ServerType, result.ServerVersion)
	fmt.Fprintf(w, "API version: %s\n", result.Version)
	if result.OpenSubsonic {
		fmt.Fprintln(w, "OpenSubsonic server")
	}

	return nil
}

// runMPD starts the MPD server and blocks until it fails.
func runMPD(w io.Writer, args RunArgs) error {
	srv := mpd.NewServer(":"+args.MPDPort, mpd.Credentials{
		Username: args.Username,
		Password: args.Password,
		Server:   client.New(args.ServerURL),
	})
	srv.SetDebug(args.Debug)

	// Pre-fetch indexes so lsinfo responds instantly.
	if err := srv.LoadIndexes(); err != nil {
		return fmt.Errorf("loading artist indexes: %w", err)
	}

	if err := srv.ListenAndServe(); err != nil {
		return fmt.Errorf("mpd server: %w", err)
	}
	return nil
}
