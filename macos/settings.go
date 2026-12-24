package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const proxySetting = "respect_system_proxy"

var (
	settingLine       = regexp.MustCompile(`(?m)^[ \t]*respect_system_proxy[ \t]+[^\r\n]*?[ \t]+(true|false)[ \t]*\r?$`)
	settingFlag       = regexp.MustCompile(`(?:^|[^\w-])['"]?respect_system_proxy['"]?[ \t]*=[ \t]*(true|false)\b`)
	settingInline     = regexp.MustCompile(`(?m)^\x{FEFF}?[ \t]*['"]?features['"]?[ \t]*=[ \t]*\{[ \t]*`)
	settingAddition   = regexp.MustCompile(`^(?:\n?\[features\]\n)?(?:features\.)?respect_system_proxy = true\n$`)
	errSettingChanged = errors.New("Codex 配置已被其他程序更新，请刷新后重试。")
	errSettingRead    = errors.New("无法读取 Codex 配置或备份，请检查文件权限。")
	errSettingWrite   = errors.New("无法保存 Codex 配置，请检查目录权限和可用空间。")
)

type settingFile struct {
	text string
	info os.FileInfo
}

func settingPath(home string) (string, error) {
	if !filepath.IsAbs(home) {
		return "", errors.New("未找到 Codex 配置目录。")
	}
	info, err := os.Lstat(filepath.Clean(home))
	if err == nil && !info.IsDir() {
		return "", errors.New("Codex 配置目录是链接或无效目录。")
	}
	if err != nil && !os.IsNotExist(err) {
		return "", errSettingRead
	}
	return filepath.Join(home, "config.toml"), nil
}

func loadSettingFile(path string) (settingFile, error) {
	var s settingFile
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, errSettingRead
	}
	if !info.Mode().IsRegular() {
		return s, errors.New("配置或备份是链接或非常规文件，无法安全操作。")
	}
	f, err := os.Open(path)
	if err != nil {
		return s, errSettingRead
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return s, errSettingChanged
	}
	data, err := io.ReadAll(f)
	if err != nil || !utf8.Valid(data) {
		return s, errSettingRead
	}
	return settingFile{string(data), actual}, nil
}

// Codex only ever edits a private copy. Keep the working directory separate too.
func stageSetting(ctx context.Context, cli, text string, enable bool) (string, error) {
	dir, err := os.MkdirTemp("", "CodexProxy-")
	if err != nil {
		return "", errSettingWrite
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "config.toml")
	if os.WriteFile(path, []byte(text), 0600) != nil {
		return "", errSettingWrite
	}
	args := []string{"features", "list"}
	if enable {
		args = []string{"features", "enable", proxySetting}
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	out, err := runCLI(ctx, dir, cli, args...)
	if ctx.Err() != nil {
		return "", errors.New("Codex 读取配置超时或已取消。")
	}
	if err != nil {
		return "", errors.New("Codex 无法解析配置，请检查 config.toml。")
	}
	if enable {
		edited, err := loadSettingFile(path)
		return edited.text, err
	}
	match := settingLine.FindSubmatch(out)
	if match == nil {
		return "", errors.New("当前 Codex 版本不支持系统代理选项。")
	}
	return string(match[1]), nil
}

func readSetting(ctx context.Context, home, cli string) (bool, error) {
	path, err := settingPath(home)
	if err != nil {
		return false, err
	}
	config, err := loadSettingFile(path)
	if err != nil {
		return false, err
	}
	value, err := stageSetting(ctx, cli, config.text, false)
	return value == "true", err
}

func writeSetting(ctx context.Context, home, cli string, enabled bool) error {
	path, err := settingPath(home)
	if err != nil {
		return err
	}
	original, err := loadSettingFile(path)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	value, err := stageSetting(ctx, cli, original.text, false)
	if err != nil || value == strconv.FormatBool(enabled) {
		return err
	}
	backup := path + ".proxy-switch.bak"
	previous, err := loadSettingFile(backup)
	if err != nil {
		return err
	}
	result, err := editSetting(ctx, cli, original.text, previous.text, enabled)
	if err != nil {
		return err
	}
	if os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return errSettingWrite
	}
	lock := path + ".proxy-switch.lock"
	if os.Mkdir(lock, 0700) != nil {
		return errors.New("配置正在保存或目录不可写，请刷新后重试。")
	}
	defer os.Remove(lock)
	if err := original.check(path); err != nil {
		return err
	}
	if original.info != nil {
		if err := previous.replace(ctx, backup, original.text); err != nil {
			return err
		}
	}
	return original.replace(ctx, path, result)
}

func editSetting(ctx context.Context, cli, before, previous string, enabled bool) (string, error) {
	target := strconv.FormatBool(enabled)
	verify := func(candidate string) (bool, error) {
		value, err := stageSetting(ctx, cli, candidate, false)
		return value == target, err
	}
	// Only restore a backup when the insertion is the entire difference.
	if !enabled && settingInsertion(previous, before) == before {
		if ok, err := verify(previous); ok || err != nil {
			return previous, err
		}
	}
	// A match in a comment or a string cannot change the effective setting.
	attempts := 0
	for _, m := range settingFlag.FindAllStringSubmatchIndex(before, -1) {
		if before[m[2]:m[3]] == target {
			continue
		}
		attempts++
		if attempts > 12 {
			break
		}
		candidate := before[:m[2]] + target + before[m[3]:]
		if ok, err := verify(candidate); ok || err != nil {
			return candidate, err
		}
	}
	if enabled {
		edited, err := stageSetting(ctx, cli, before, true)
		if err != nil {
			return "", err
		}
		if candidate := settingInsertion(before, edited); candidate != "" {
			if ok, err := verify(candidate); ok || err != nil {
				return candidate, err
			}
		}
	}
	return "", errors.New("无法单独更新系统代理选项，请检查 Codex 配置。")
}

func settingNormalized(s string) string {
	s = strings.ReplaceAll(strings.TrimPrefix(s, "\uFEFF"), "\r\n", "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return s
}

// Accept just the inserted feature, preserving all original bytes, including
// the optional BOM, mixed line endings and the absence of a final newline.
func settingInsertion(source, edited string) string {
	old, next := settingNormalized(source), settingNormalized(edited)
	extra := len(next) - len(old)
	if extra > 0 {
		pos := 0
		for i := 0; i < len(old) && old[i] == next[i]; i++ {
			if old[i] == '\n' {
				pos = i + 1
			}
		}
		for pass := 0; pass < 2; pass++ {
			addition := next[pos : pos+extra]
			if settingAddition.MatchString(addition) && next[pos+extra:] == old[pos:] {
				nl := "\n"
				if strings.Contains(source, "\r\n") {
					nl = "\r\n"
				}
				index := len(source) - len(strings.TrimPrefix(source, "\uFEFF"))
				for i := 0; i < pos && index < len(source); i++ {
					if strings.HasPrefix(source[index:], "\r\n") {
						index++
					}
					index++
				}
				if index == len(source) && old != "" && !strings.HasSuffix(source, "\n") {
					addition = "\n" + strings.TrimSuffix(addition, "\n")
				}
				return source[:index] + strings.ReplaceAll(addition, "\n", nl) + source[index:]
			}
			if pos == 0 {
				break
			}
			pos = strings.LastIndexByte(old[:pos-1], '\n') + 1
		}
	}
	if m := settingInline.FindStringIndex(source); m != nil && m[1] < len(source) {
		addition := proxySetting + " = true"
		if source[m[1]] != '}' {
			addition += ", "
		}
		return source[:m[1]] + addition + source[m[1]:]
	}
	return ""
}

func (s settingFile) check(path string) error {
	current, err := loadSettingFile(path)
	if err != nil {
		return err
	}
	if current.text != s.text || (s.info == nil) != (current.info == nil) || (s.info != nil && !os.SameFile(s.info, current.info)) {
		return errSettingChanged
	}
	return nil
}

func (s settingFile) replace(ctx context.Context, path, text string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".codex-proxy-*")
	if err != nil {
		return errSettingWrite
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(text)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err != nil || closeErr != nil {
		return errSettingWrite
	}
	if ctx.Err() != nil {
		return errors.New("保存配置超时或已取消。")
	}
	if err := s.check(path); err != nil {
		return err
	}
	if s.info == nil {
		// An atomic create must never replace a file that appeared meanwhile.
		err = os.Link(tmp.Name(), path)
	} else {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return errSettingWrite
	}
	return nil
}
