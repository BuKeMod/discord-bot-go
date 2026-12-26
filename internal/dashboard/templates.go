package dashboard

import (
	"embed"
	"html/template"
)

//go:embed templates/*.html templates/style.css
var files embed.FS
var templates = template.Must(template.ParseFS(files, "templates/*.html"))
var style = func() string {
	b, err := files.ReadFile("templates/style.css")
	if err != nil {
		panic(err)
	}
	return string(b)
}()
