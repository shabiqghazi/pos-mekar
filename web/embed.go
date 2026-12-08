// Package web menyimpan file web app kasir dan admin yang ikut tertanam di .exe.
package web

import "embed"

//go:embed kasir admin shared vendor
var Files embed.FS
