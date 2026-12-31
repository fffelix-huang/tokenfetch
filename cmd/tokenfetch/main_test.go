package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fffelix-huang/tokenfetch/internal/completion"
)

// Every long flag in --help must be offered by every completion script.
func TestCompletionsCoverHelp(t *testing.T) {
	flags := regexp.MustCompile(`--([a-z]+)`).FindAllStringSubmatch(usageText, -1)
	require.GreaterOrEqual(t, len(flags), 10, "too few flags in usageText")
	for shell, script := range map[string]string{"bash": completion.Bash, "zsh": completion.Zsh, "fish": completion.Fish} {
		for _, f := range flags {
			name := f[1]
			assert.True(t, strings.Contains(script, "--"+name) || strings.Contains(script, "-l "+name),
				"%s completion missing --%s", shell, name)
		}
	}
}

// Every command in --help must be offered by every completion script.
func TestCompletionsCoverCommands(t *testing.T) {
	for _, cmd := range []string{"ingest", "service", "install", "uninstall", "status", "hourly", "daily", "weekly"} {
		require.Contains(t, usageText+serviceUsage, cmd, "not in help; update this test")
		for shell, script := range map[string]string{"bash": completion.Bash, "zsh": completion.Zsh, "fish": completion.Fish} {
			assert.Contains(t, script, cmd, "%s completion missing %s", shell, cmd)
		}
	}
}

func TestSetColor(t *testing.T) {
	for _, when := range []string{"auto", "always", "never"} {
		assert.NoError(t, setColor(when), "setColor(%q)", when)
	}
	assert.Error(t, setColor("sometimes"), "invalid --color value should fail")
}

// go run builds under the temp dir; on macOS that path resolves through the
// /var -> /private/var symlink, so the check must compare resolved paths.
func TestUnderTempDir(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	assert.True(t, underTempDir(filepath.Join(dir, "exe", "tokenfetch")), "resolved temp path")
	assert.True(t, underTempDir(filepath.Join(os.TempDir(), "go-build1", "tokenfetch")), "unresolved temp path")
	assert.False(t, underTempDir("/usr/local/bin/tokenfetch"))
}

// The service must not point into a versioned Cellar dir: brew upgrade deletes it.
func TestStableExe(t *testing.T) {
	prefix, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	keg := filepath.Join(prefix, "Cellar", "tokenfetch", "0.6.0")
	exe := filepath.Join(keg, "bin", "tokenfetch")
	require.NoError(t, os.MkdirAll(filepath.Dir(exe), 0o755))
	require.NoError(t, os.WriteFile(exe, nil, 0o755))
	assert.Equal(t, exe, stableExe(exe), "no symlink: unchanged")

	require.NoError(t, os.MkdirAll(filepath.Join(prefix, "opt"), 0o755))
	require.NoError(t, os.Symlink(keg, filepath.Join(prefix, "opt", "tokenfetch")))
	assert.Equal(t, filepath.Join(prefix, "opt", "tokenfetch", "bin", "tokenfetch"), stableExe(exe), "not linked into bin")

	link := filepath.Join(prefix, "bin", "tokenfetch")
	require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
	require.NoError(t, os.Symlink(exe, link))
	assert.Equal(t, link, stableExe(exe))

	other := filepath.Join(prefix, "go", "bin", "tokenfetch")
	assert.Equal(t, other, stableExe(other), "not Homebrew: unchanged")
}
