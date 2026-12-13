module github.com/herlanai/omnilog/examples/omniflux

go 1.25.0

toolchain go1.27.5

require (
	github.com/herlanai/omniflux v0.0.0
	github.com/herlanai/omnilog v0.0.0
)

require (
	github.com/herlanai/omnison v0.1.4 // indirect
	github.com/mattn/go-colorable v0.1.14 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/rs/zerolog v1.35.1 // indirect
	golang.org/x/sys v0.41.0 // indirect
)

replace github.com/herlanai/omniflux => ../../../omniflux

replace github.com/herlanai/omnilog => ../..
