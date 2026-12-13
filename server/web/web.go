// Package web zawiera pliki panelu wbudowane w program. index.html jest osobno w paczce (BRYGADZISTA_WEB).
package web

import "embed"

//go:embed app.css app.js
var Files embed.FS
