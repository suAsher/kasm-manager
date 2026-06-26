package main

import "embed"

//go:embed all:dist
var webAssets embed.FS
