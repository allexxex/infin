module infin.local/apple-tools

go 1.26.0

require github.com/sagernet/gomobile v0.1.13

require (
	golang.org/x/mod v0.27.0 // indirect
	golang.org/x/sync v0.16.0 // indirect
	golang.org/x/tools v0.36.0 // indirect
)

tool (
	github.com/sagernet/gomobile/cmd/gobind
	github.com/sagernet/gomobile/cmd/gomobile
)
