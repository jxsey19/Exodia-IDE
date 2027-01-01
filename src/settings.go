package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type Settings struct {
	FontSize         int
	TabWidth         int
	Autosave         bool
	AutosaveInterval int
	ThemeIndex       int
	UILanguage       string
	FormatOnSave     bool
}

func detectSystemThemeIndex() int {
	if cs := strings.ToLower(os.Getenv("GTK_THEME")); strings.Contains(cs, "forest") || strings.Contains(cs, "green") {
		if idx := themeIndexByName("Forest"); idx >= 0 {
			return idx
		}
	}
	if out, err := exec.Command("gsettings", "get", "org.gnome.desktop.interface", "color-scheme").Output(); err == nil {
		s := strings.ToLower(strings.TrimSpace(string(out)))
		if strings.Contains(s, "light") {
			if idx := themeIndexByName("Paper"); idx >= 0 {
				return idx
			}
		}
	}
	return 0
}

func defaultSettings() Settings {
	return Settings{
		FontSize:         16,
		TabWidth:         4,
		Autosave:         true,
		AutosaveInterval: 30,
		ThemeIndex:       detectSystemThemeIndex(),
		UILanguage:       "fr",
		FormatOnSave:     false,
	}
}

func configPath() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "exodia", "config.toml")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		home = "."
	}
	return filepath.Join(home, ".config", "exodia", "config.toml")
}

func loadSettings() Settings {
	s := defaultSettings()

	data, err := os.ReadFile(configPath())
	if err != nil {
		return s
	}

	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		eq := strings.Index(line, "=")
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		if idx := strings.Index(val, " #"); idx >= 0 {
			val = strings.TrimSpace(val[:idx])
		}
		val = strings.Trim(val, "\"'")

		switch key {
		case "font_size":
			if n, err := strconv.Atoi(val); err == nil && n >= 8 && n <= 40 {
				s.FontSize = n
			}
		case "tab_width":
			if n, err := strconv.Atoi(val); err == nil && n >= 1 && n <= 16 {
				s.TabWidth = n
			}
		case "autosave":
			switch strings.ToLower(val) {
			case "true", "1", "yes", "on":
				s.Autosave = true
			case "false", "0", "no", "off":
				s.Autosave = false
			}
		case "autosave_interval":
			if n, err := strconv.Atoi(val); err == nil && n >= 1 && n <= 3600 {
				s.AutosaveInterval = n
			}
		case "theme":
			if strings.EqualFold(val, "auto") || strings.EqualFold(val, "system") {
				s.ThemeIndex = detectSystemThemeIndex()
			} else if n, err := strconv.Atoi(val); err == nil && n >= 0 && n < len(Themes) {
				s.ThemeIndex = n
			} else if idx := themeIndexByName(val); idx >= 0 {
				s.ThemeIndex = idx
			}
		case "ui_language", "language":
			v := strings.ToLower(val)
			for _, opt := range supportedUILanguages {
				if v == opt.Code || strings.HasPrefix(v, opt.Code+"-") || strings.HasPrefix(v, opt.Code+"_") {
					s.UILanguage = opt.Code
					break
				}
			}
		case "format_on_save":
			switch strings.ToLower(val) {
			case "true", "1", "yes", "on":
				s.FormatOnSave = true
			case "false", "0", "no", "off":
				s.FormatOnSave = false
			}
		}
	}

	if s.FontSize < 8 || s.FontSize > 40 {
		s.FontSize = 16
	}
	if s.TabWidth < 1 || s.TabWidth > 16 {
		s.TabWidth = 4
	}
	if s.AutosaveInterval < 1 || s.AutosaveInterval > 3600 {
		s.AutosaveInterval = 30
	}
	if s.ThemeIndex < 0 || s.ThemeIndex >= len(Themes) {
		s.ThemeIndex = 0
	}
	s.UILanguage = normalizeUILanguage(s.UILanguage)
	return s
}

func saveSettings(s Settings) {
	path := configPath()
	_ = os.MkdirAll(filepath.Dir(path), 0755)

	var sb strings.Builder
	sb.WriteString("# Exodia configuration\n")
	sb.WriteString("# Emplacement : ")
	sb.WriteString(path)
	sb.WriteString("\n\n")

	sb.WriteString(fmt.Sprintf("font_size = %d\n", s.FontSize))
	sb.WriteString(fmt.Sprintf("tab_width = %d\n", s.TabWidth))
	sb.WriteString(fmt.Sprintf("autosave = %v\n", s.Autosave))
	sb.WriteString(fmt.Sprintf("autosave_interval = %d\n", s.AutosaveInterval))
	sb.WriteString(fmt.Sprintf("theme = %d\n", s.ThemeIndex))
	sb.WriteString(fmt.Sprintf("ui_language = %q\n", s.UILanguage))
	sb.WriteString(fmt.Sprintf("format_on_save = %v\n", s.FormatOnSave))

	sb.WriteString("\n# Thèmes disponibles :\n")
	for i, th := range Themes {
		sb.WriteString(fmt.Sprintf("#   %d = %s\n", i, th.Name))
	}
	sb.WriteString("# ui_language : \"fr\", \"en\", \"es\", \"pt\", \"it\", \"ru\", \"ar\" ou \"zh\"\n")

	_ = os.WriteFile(path, []byte(sb.String()), 0644)
}
