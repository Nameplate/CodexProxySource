package main

import (
	"context"
	"debug/macho"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// The signing organization changed names. Pin OpenAI's stable Team ID
// and require an Apple-issued Developer ID Application certificate.
const cliRequirement = `=anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = "2DC432GLL2"`

func cliCandidates() []string {
	user, _ := os.UserHomeDir()
	apps := []string{"/Applications"}
	if filepath.IsAbs(user) {
		apps = append(apps, filepath.Join(user, "Applications"))
	}
	var paths []string
	// The newer bin/codex is often a shell wrapper. Go straight to the signed binary.
	for _, name := range []string{"ChatGPT.app", "Codex.app"} {
		for _, dir := range apps {
			resources := filepath.Join(dir, name, "Contents/Resources")
			for _, rel := range []string{"codex-cli/CodexCLI.app/Contents/MacOS/codex", "codex-cli/bin/codex", "codex"} {
				paths = append(paths, filepath.Join(resources, rel))
			}
		}
	}
	if dir := os.Getenv("CODEX_INSTALL_DIR"); filepath.IsAbs(dir) {
		paths = append(paths, filepath.Join(dir, "codex"))
	}
	home := os.Getenv("CODEX_HOME")
	if filepath.IsAbs(user) {
		paths = append(paths, filepath.Join(user, ".local/bin/codex"))
		if home == "" {
			home = filepath.Join(user, ".codex")
		}
	}
	if filepath.IsAbs(home) {
		dir := filepath.Join(home, "packages/standalone/current")
		paths = append(paths, filepath.Join(dir, "bin/codex"), filepath.Join(dir, "codex"))
	}
	const target = "aarch64-apple-darwin"
	for _, prefix := range []string{"/opt/homebrew", "/usr/local"} {
		paths = append(paths, filepath.Join(prefix, "bin/codex"))
		modules := filepath.Join(prefix, "lib/node_modules/@openai")
		pkg := "codex-darwin-arm64"
		for _, name := range []string{filepath.Join("codex/node_modules/@openai", pkg), pkg, "codex"} {
			base := filepath.Join(modules, name, "vendor", target)
			paths = append(paths, filepath.Join(base, "bin/codex"), filepath.Join(base, "codex/codex"))
		}
	}
	return paths
}

func nativeCLI(path string) bool {
	fat, err := macho.OpenFat(path)
	if err == nil {
		defer fat.Close()
		for _, arch := range fat.Arches {
			if arch.Cpu == macho.CpuArm64 && arch.Type == macho.TypeExec {
				return true
			}
		}
		return false
	}
	if err != macho.ErrNotFat {
		return false
	}
	file, err := macho.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	return file.Cpu == macho.CpuArm64 && file.Type == macho.TypeExec
}

func findCLI(ctx context.Context) (string, error) {
	seen := make(map[string]bool)
	for _, candidate := range cliCandidates() {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		path, err := filepath.EvalSymlinks(candidate)
		if err != nil || !filepath.IsAbs(path) || seen[path] {
			continue
		}
		seen[path] = true
		before, err := os.Lstat(path)
		if err != nil || !before.Mode().IsRegular() || before.Mode().Perm()&0111 == 0 {
			continue
		}
		verify, cancel := context.WithTimeout(ctx, 8*time.Second)
		err = exec.CommandContext(verify, "/usr/bin/codesign", "--verify", "--strict", "--all-architectures",
			"-R", cliRequirement, path).Run()
		cancel()
		if err != nil || !nativeCLI(path) {
			continue
		}
		after, err := os.Lstat(path)
		if err == nil && os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime() == after.ModTime() {
			return path, nil
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if len(seen) > 0 {
		return "", errors.New("未找到签名有效且适合本机芯片的 Codex，请更新官方应用或命令行工具。")
	}
	return "", errors.New("未找到 Codex，请将官方应用装入“应用程序”文件夹，或安装官方命令行工具。")
}
