package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

const ConfigFile = ".git-release.toml"

// Config is the content of .git-release.toml.
type Config struct {
	Branch    string   `toml:"branch"`
	TagPrefix *string  `toml:"tag_prefix"`
	Sign      bool     `toml:"sign"`
	Annotated *bool    `toml:"annotated"`
	Pre       []string `toml:"pre"`
	Bump      []string `toml:"bump"`
	Post      []string `toml:"post"`
}

func (c Config) annotated() bool { return c.Annotated == nil || *c.Annotated }

// LoadConfig reads the config from root. A missing file yields defaults and exists=false.
func LoadConfig(root string) (cfg Config, exists bool, err error) {
	path := filepath.Join(root, ConfigFile)
	if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
		return cfg, false, nil
	}
	md, err := toml.DecodeFile(path, &cfg)
	if err != nil {
		return cfg, true, fmt.Errorf("%s: %w", ConfigFile, err)
	}
	if un := md.Undecoded(); len(un) > 0 {
		keys := make([]string, len(un))
		for i, k := range un {
			keys[i] = k.String()
		}
		return cfg, true, fmt.Errorf("%s: unknown key(s): %s", ConfigFile, strings.Join(keys, ", "))
	}
	if cfg.TagPrefix != nil && *cfg.TagPrefix != "" && *cfg.TagPrefix != "v" {
		return cfg, true, fmt.Errorf(`%s: tag_prefix must be "v" or ""`, ConfigFile)
	}
	return cfg, true, nil
}

var tagPrefixLine = regexp.MustCompile(`(?m)^(?:#[ \t]*)?tag_prefix[ \t]*=.*$`)

// SaveTagPrefix sets tag_prefix. A missing file is created fully populated; an existing
// file is edited in place so the user's own content survives.
func SaveTagPrefix(root, prefix string) error {
	path := filepath.Join(root, ConfigFile)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return os.WriteFile(path, []byte(RenderConfig(Config{TagPrefix: &prefix})), 0o644)
	}
	if err != nil {
		return err
	}
	line := "tag_prefix = " + tomlString(prefix)
	if loc := tagPrefixLine.FindIndex(b); loc != nil {
		b = append(append(append([]byte{}, b[:loc[0]]...), line...), b[loc[1]:]...)
	} else {
		s := string(b)
		if s != "" && !strings.HasSuffix(s, "\n") {
			s += "\n"
		}
		b = []byte(s + line + "\n")
	}
	return os.WriteFile(path, b, 0o644)
}

// RewriteConfig re-renders the existing config in the canonical commented form.
func RewriteConfig(root string) error {
	cfg, exists, err := LoadConfig(root)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%s does not exist (use: git release config --init)", ConfigFile)
	}
	return os.WriteFile(filepath.Join(root, ConfigFile), []byte(RenderConfig(cfg)), 0o644)
}

func tomlString(s string) string {
	var buf bytes.Buffer
	_ = toml.NewEncoder(&buf).Encode(map[string]string{"v": s})
	return strings.TrimSuffix(strings.TrimPrefix(buf.String(), "v = "), "\n")
}

func tomlList(key string, items []string) string {
	if len(items) == 0 {
		return key + " = []"
	}
	q := make([]string, len(items))
	for i, it := range items {
		q[i] = tomlString(it)
	}
	if inline := key + " = [" + strings.Join(q, ", ") + "]"; len(items) == 1 && len(inline) <= 80 {
		return inline
	}
	return key + " = [\n  " + strings.Join(q, ",\n  ") + ",\n]"
}

func commentOut(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight("# "+l, " ")
	}
	return strings.Join(lines, "\n")
}

// RenderConfig produces the fully commented config file. Values set in cfg are active;
// everything else appears as a commented example.
func RenderConfig(cfg Config) string {
	var b strings.Builder
	b.WriteString("# git-release configuration. All keys are optional.\n")
	section := func(doc, active, example string, set bool) {
		b.WriteString("\n")
		for _, l := range strings.Split(doc, "\n") {
			b.WriteString("# " + l + "\n")
		}
		if set {
			b.WriteString(active + "\n")
		} else {
			b.WriteString(commentOut(example) + "\n")
		}
	}
	section("Release branch. Default: the remote's default branch.",
		"branch = "+tomlString(cfg.Branch), `branch = "main"`, cfg.Branch != "")
	prefix := ""
	if cfg.TagPrefix != nil {
		prefix = *cfg.TagPrefix
	}
	section("Tag style: \"v\" (v1.2.3) or \"\" (1.2.3). Auto-detected from existing tags.",
		"tag_prefix = "+tomlString(prefix), `tag_prefix = "v"`, cfg.TagPrefix != nil)
	section("Create a signed tag.", fmt.Sprintf("sign = %v", cfg.Sign), "sign = false", cfg.Sign)
	annotated := cfg.annotated()
	section("Create an annotated tag (ignored when sign = true).",
		fmt.Sprintf("annotated = %v", annotated), "annotated = true", cfg.Annotated != nil)
	section("Checks. Run in order, stop at the first failure. Must not modify the worktree.",
		tomlList("pre", cfg.Pre), `pre = ["make test", "make lint"]`, len(cfg.Pre) > 0)
	section("File changes for the release. Tracked-file changes are committed as \"release: <tag>\".\n"+
		"Environment: GIT_RELEASE_VERSION, GIT_RELEASE_TAG, GIT_RELEASE_PREVIOUS, GIT_RELEASE_BRANCH",
		tomlList("bump", cfg.Bump),
		tomlList("bump", []string{`jq '.version="$GIT_RELEASE_VERSION"' package.json > package.json.tmp && mv package.json.tmp package.json`}),
		len(cfg.Bump) > 0)
	section("Runs after the tag exists. Nothing is pushed unless you do it here.",
		tomlList("post", cfg.Post), `post = ["git push origin HEAD --follow-tags"]`, len(cfg.Post) > 0)
	return b.String()
}
