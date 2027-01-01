package main

var uiLanguage = "fr"

type UILanguageOption struct {
	Code string
	Name string
}

// supportedUILanguages liste les langues de l'interface disponibles.
var supportedUILanguages = []UILanguageOption{
	{Code: "fr", Name: "Français"},
	{Code: "en", Name: "English"},
	{Code: "es", Name: "Español"},
	{Code: "pt", Name: "Português"},
	{Code: "it", Name: "Italiano"},
	{Code: "ru", Name: "Русский"},
	{Code: "ar", Name: "العربية"},
	{Code: "zh", Name: "中文"},
}

func normalizeUILanguage(lang string) string {
	for _, l := range supportedUILanguages {
		if l.Code == lang {
			return lang
		}
	}
	return "fr"
}

func setUILanguage(lang string) {
	uiLanguage = normalizeUILanguage(lang)
}

// tr retourne la chaîne traduite dans la langue de l'interface.
// Le français et l'anglais sont fournis explicitement, les autres langues
// utilisent le dictionnaire de translations.go (repli sur l'anglais).
func tr(fr, en string) string {
	switch uiLanguage {
	case "fr":
		return fr
	case "en":
		return en
	default:
		if m, ok := translations[uiLanguage]; ok {
			if v, ok := m[en]; ok && v != "" {
				return v
			}
		}
		return en
	}
}
