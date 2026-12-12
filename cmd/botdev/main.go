// Command botdev runs or builds a checkout of the bot on the development machine.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"personal-discord-bot/internal/featurename"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: go run ./cmd/botdev run [bot flags] | new NAME | build [-os OS] [-arch CPU] | release [-version vX.Y.Z] [-out DIR]")
	}
	switch args[0] {
	case "run":
		if err := generateFeatures(); err != nil {
			return err
		}
		cmd := exec.Command("go", append([]string{"run", ".", "-sync-commands"}, args[1:]...)...)
		return invoke(cmd)
	case "release":
		return release(args[1:])
	case "build":
		return build(args[1:])
	case "new":
		if len(args) != 2 {
			return fmt.Errorf("usage: go run ./cmd/botdev new NAME")
		}
		return newFeature(args[1])
	default:
		return fmt.Errorf("unknown botdev command %q. Use run, new, build or release", args[0])
	}
}

func newFeature(name string) error {
	if !featurename.Valid(name) {
		return fmt.Errorf("invalid feature name %q. Use a lowercase Go package name such as daily_quote", name)
	}
	entries, err := os.ReadDir("features")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), name) {
			return fmt.Errorf("feature already exists: %s", entry.Name())
		}
	}
	template, err := os.ReadFile(filepath.Join("examples", "hello", "feature.go"))
	if err != nil {
		return err
	}
	source := strings.NewReplacer("package hello", "package "+name,
		`"hello"`, strconv.Quote(name),
		`"Say hello"`, strconv.Quote("Run /"+name),
	).Replace(string(template))
	dir := filepath.Join("features", name)
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}
	path := filepath.Join(dir, "feature.go")
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		_ = os.Remove(path)
		_ = os.Remove(dir)
		return err
	}
	fmt.Println("Created", path)
	return nil
}

func generateFeatures() error {
	cmd := exec.Command("go", "run", "./cmd/featuregen")
	cmd.Env = append(os.Environ(), "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
	return invoke(cmd)
}

func build(args []string) error {
	flags := flag.NewFlagSet("build", flag.ContinueOnError)
	targetOS := flags.String("os", runtime.GOOS, "Target operating system: linux, windows or darwin")
	targetCPU := flags.String("arch", runtime.GOARCH, "Target CPU: amd64 or arm64")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected build argument %q", flags.Arg(0))
	}
	if (*targetOS != "linux" && *targetOS != "windows" && *targetOS != "darwin") ||
		(*targetCPU != "amd64" && *targetCPU != "arm64") {
		return fmt.Errorf("unsupported target %s/%s. Choose linux, windows or darwin and amd64 or arm64", *targetOS, *targetCPU)
	}
	if err := generateFeatures(); err != nil {
		return err
	}
	if err := os.MkdirAll("bin", 0755); err != nil {
		return err
	}
	output := filepath.Join("bin", binaryName(*targetOS, *targetCPU))
	if err := compileBot(output, *targetOS, *targetCPU, ""); err != nil {
		return err
	}
	fmt.Println("Built", output)
	return nil
}

func binaryName(targetOS, targetCPU string) string {
	name := fmt.Sprintf("discord-bot-%s-%s", targetOS, targetCPU)
	if targetOS == "windows" {
		name += ".exe"
	}
	return name
}

func compileBot(output, targetOS, targetCPU, version string) error {
	stage, err := os.CreateTemp(filepath.Dir(output), ".discord-bot-*")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	if err := stage.Close(); err != nil {
		return err
	}
	args := []string{"build", "-trimpath"}
	ldflags := "-s -w"
	if version != "" {
		args = append(args, "-buildvcs=false")
		ldflags += " -X main.releaseVersion=" + version
	}
	cmd := exec.Command("go", append(args, "-ldflags="+ldflags, "-o", stage.Name(), ".")...)
	cmd.Env = append(os.Environ(), "GOOS="+targetOS, "GOARCH="+targetCPU, "CGO_ENABLED=0")
	if err := invoke(cmd); err != nil {
		return err
	}
	if err := os.Chmod(stage.Name(), 0755); err != nil {
		return err
	}
	if err := os.Rename(stage.Name(), output); err != nil {
		return err
	}
	return nil
}

func invoke(cmd *exec.Cmd) error {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", cmd.String(), err)
	}
	return nil
}
