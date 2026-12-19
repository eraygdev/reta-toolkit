module github.com/eraygdev/reta-toolkit

go 1.26.0

require (
	golang.org/x/crypto v0.59.0
	golang.org/x/term v0.48.0
)

require golang.org/x/sys v0.50.0

require (
	github.com/eraygdev/reta-apply v0.2.0
	github.com/eraygdev/reta-export v0.1.0
	github.com/eraygdev/reta-system v0.1.0
)

replace (
	github.com/eraygdev/reta-apply => ../reta-apply
	github.com/eraygdev/reta-export => ../reta-export
	github.com/eraygdev/reta-system => ../reta-system
)
