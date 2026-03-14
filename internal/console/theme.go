package console

import (
	"fmt"
	"strings"
)

type Theme struct {
	enabled bool
	name    string
	palette palette
}

type palette struct {
	title     string
	prompt    string
	muted     string
	info      string
	success   string
	warning   string
	error     string
	tool      string
	assistant string
	usage     string
}

func NewTheme(colorMode, name string, interactive bool) (Theme, error) {
	rawColorMode := colorMode
	colorMode = normalizeColorMode(colorMode)
	if colorMode == "" {
		return Theme{}, fmt.Errorf("unsupported color mode %q; supported values are auto, always, never", rawColorMode)
	}

	rawName := name
	name = normalizeThemeName(name)
	palette, ok := palettes[name]
	if !ok {
		return Theme{}, fmt.Errorf("unsupported theme %q; supported values are default, ocean, sunset", rawName)
	}

	enabled := false
	switch colorMode {
	case "always":
		enabled = true
	case "auto":
		enabled = interactive
	case "never":
		enabled = false
	}

	return Theme{
		enabled: enabled,
		name:    name,
		palette: palette,
	}, nil
}

func (t Theme) Name() string {
	if t.name == "" {
		return "default"
	}
	return t.name
}

func (t Theme) Prompt(s string) string {
	return t.wrap(t.palette.prompt, s)
}

func (t Theme) Title(s string) string {
	return t.wrap(t.palette.title, s)
}

func (t Theme) Muted(s string) string {
	return t.wrap(t.palette.muted, s)
}

func (t Theme) Info(s string) string {
	return t.wrap(t.palette.info, s)
}

func (t Theme) Success(s string) string {
	return t.wrap(t.palette.success, s)
}

func (t Theme) Warning(s string) string {
	return t.wrap(t.palette.warning, s)
}

func (t Theme) Error(s string) string {
	return t.wrap(t.palette.error, s)
}

func (t Theme) Tool(s string) string {
	return t.wrap(t.palette.tool, s)
}

func (t Theme) Assistant(s string) string {
	return t.wrap(t.palette.assistant, s)
}

func (t Theme) Usage(s string) string {
	return t.wrap(t.palette.usage, s)
}

func (t Theme) wrap(code, s string) string {
	if !t.enabled || code == "" || s == "" {
		return s
	}
	return code + s + "\x1b[0m"
}

func normalizeColorMode(mode string) string {
	switch strings.TrimSpace(strings.ToLower(mode)) {
	case "", "auto":
		return "auto"
	case "always":
		return "always"
	case "never":
		return "never"
	default:
		return ""
	}
}

func normalizeThemeName(name string) string {
	switch strings.TrimSpace(strings.ToLower(name)) {
	case "", "default":
		return "default"
	case "ocean":
		return "ocean"
	case "sunset":
		return "sunset"
	default:
		return name
	}
}

var palettes = map[string]palette{
	"default": {
		title:     "\x1b[1;36m",
		prompt:    "\x1b[1;34m",
		muted:     "\x1b[2;37m",
		info:      "\x1b[36m",
		success:   "\x1b[32m",
		warning:   "\x1b[33m",
		error:     "\x1b[31m",
		tool:      "\x1b[35m",
		assistant: "\x1b[1;36m",
		usage:     "\x1b[2;36m",
	},
	"ocean": {
		title:     "\x1b[1;96m",
		prompt:    "\x1b[1;94m",
		muted:     "\x1b[2;37m",
		info:      "\x1b[96m",
		success:   "\x1b[92m",
		warning:   "\x1b[93m",
		error:     "\x1b[91m",
		tool:      "\x1b[95m",
		assistant: "\x1b[1;96m",
		usage:     "\x1b[2;94m",
	},
	"sunset": {
		title:     "\x1b[1;91m",
		prompt:    "\x1b[1;93m",
		muted:     "\x1b[2;37m",
		info:      "\x1b[33m",
		success:   "\x1b[32m",
		warning:   "\x1b[91m",
		error:     "\x1b[31m",
		tool:      "\x1b[95m",
		assistant: "\x1b[1;91m",
		usage:     "\x1b[2;93m",
	},
}
