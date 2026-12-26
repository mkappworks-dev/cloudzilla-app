package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// Must stay a var: release builds set it with -ldflags "-X main.version=<tag>".
var version = "dev"

type app struct {
	stdin         io.Reader
	stdout        io.Writer
	stderr        io.Writer
	stdinTTY      bool
	stdoutTTY     bool
	getenv        func(string) string
	newStore      func(insecure bool) (*cli.Store, error)
	clock         cli.Clock
	hostname      func() (string, error)
	openBrowser   func(url string) error
	copyClipboard func(text string) error
	http          *http.Client
	runGit        func(ctx context.Context, env []string, args ...string) error
	getwd         func() (string, error)

	jsonFlag bool
}

func (a *app) repoClient(flag string) (cli.Credentials, *cli.Client, cli.Repo, error) {
	creds, c, err := a.login()
	if err != nil {
		return creds, nil, cli.Repo{}, err
	}
	target, err := a.targetRepo(creds.Host, flag, nil)
	return creds, c, target, err
}

func (a *app) jsonOut() bool { return a.jsonFlag || !a.stdoutTTY }

func (a *app) printError(err error) { _, _ = fmt.Fprintln(a.stderr, "cz:", err) }

func exitCode(err error) int {
	var e *exitError
	if errors.As(err, &e) {
		return e.code
	}
	return 1
}

func (a *app) client(c cli.Credentials) *cli.Client {
	return &cli.Client{Host: c.Host, Token: c.Token, HTTP: a.http}
}

func newRootCmd(a *app) *cobra.Command {
	root := &cobra.Command{
		Use:           "cz",
		Short:         "Cloudzilla command-line client",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().BoolVar(&a.jsonFlag, "json", false, "print JSON (the default when stdout is not a terminal)")
	root.AddCommand(authCmd(a), apiCmd(a), repoCmd(a), issueCmd(a), prCmd(a), stackCmd(a), branchCmd(a), tagCmd(a), runCmd(a), workflowCmd(a), releaseCmd(a))
	return root
}

func main() {
	a := &app{
		stdin:     os.Stdin,
		stdout:    os.Stdout,
		stderr:    os.Stderr,
		stdinTTY:  term.IsTerminal(int(os.Stdin.Fd())),
		stdoutTTY: term.IsTerminal(int(os.Stdout.Fd())),
		getenv:    os.Getenv,
		newStore: func(insecure bool) (*cli.Store, error) {
			return cli.NewStore(insecure)
		},
		clock:         cli.SystemClock{},
		hostname:      os.Hostname,
		openBrowser:   openBrowser,
		copyClipboard: copyToClipboard,
	}
	if a.stdoutTTY {
		a.stdout = &safeWriter{w: os.Stdout}
	}
	if term.IsTerminal(int(os.Stderr.Fd())) {
		a.stderr = &safeWriter{w: os.Stderr}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := newRootCmd(a).ExecuteContext(ctx); err != nil {
		stop()
		a.printError(err)
		os.Exit(exitCode(err))
	}
}
