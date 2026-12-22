package cli

import (
	"context"
	"flag"
	"fmt"
	"runtime"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/lifecycle"
)

func runReleaseCommand(ctx context.Context, env *Env, globals Globals, args []string) int {
	if len(args) == 0 || args[0] != "build" {
		fmt.Fprintln(env.Stderr, "usage: minicloud release build --version VERSION --output DIR [--os linux] [--arch amd64]")
		return 2
	}
	fs := flag.NewFlagSet("release build", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	version := fs.String("version", "", "release version")
	output := fs.String("output", "dist", "output directory")
	source := fs.String("source-dir", ".", "MiniCloud source directory (containing go.mod)")
	goos := fs.String("os", runtime.GOOS, "target OS")
	goarch := fs.String("arch", runtime.GOARCH, "target architecture")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if strings.TrimSpace(*version) == "" {
		fmt.Fprintln(env.Stderr, "--version requis")
		return 2
	}
	runner := lifecycle.Runner(lifecycle.OSRunner{})
	if env.RunCommand != nil {
		runner = commandRunner(env.RunCommand)
	}
	archive, sums, err := lifecycle.BuildRelease(ctx, runner, *source, strings.TrimSpace(*version), *goos, *goarch, *output)
	if err != nil {
		fmt.Fprintln(env.Stderr, err)
		return 1
	}
	fmt.Fprintf(env.Stdout, "archive: %s\nchecksums: %s\n", archive, sums)
	return 0
}
