package main

// Language of the window and of the calendars: "pl" or "en".
var language = "pl"

// tr picks the text in the current language.
func tr(pl, en string) string {
	if language == "en" {
		return en
	}
	return pl
}

func setLanguage(j string) {
	language = "pl"
	if j == "en" {
		language = "en"
	}
}

const appName = "Calendar Wallpapers"

var monthNames = map[string][12]string{
	"pl": {"Styczeń", "Luty", "Marzec", "Kwiecień", "Maj", "Czerwiec",
		"Lipiec", "Sierpień", "Wrzesień", "Październik", "Listopad", "Grudzień"},
	"en": {"January", "February", "March", "April", "May", "June",
		"July", "August", "September", "October", "November", "December"},
}

// Short weekday names, starting with Sunday (like time.Weekday).
var weekdayNames = map[string][7]string{
	"pl": {"ndz", "pon", "wt", "śr", "czw", "pt", "sob"},
	"en": {"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"},
}
