package web

import "embed"

//go:embed index.html sidebar.css
var Assets embed.FS

func ReadSidebarCSS() string {
	data, err := Assets.ReadFile("sidebar.css")
	if err != nil {
		return ""
	}
	return string(data)
}
