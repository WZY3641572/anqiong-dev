package web

import "embed"

//go:embed dist/*
var embedded embed.FS

var FS = embedded
