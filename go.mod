module github.com/benpate/remote

go 1.27.4

replace github.com/benpate/uri => ../uri

require (
	github.com/benpate/derp v0.50.0
	github.com/benpate/redact v0.1.0
	github.com/benpate/rosetta v0.51.0
	github.com/benpate/uri v0.10.0
	github.com/stretchr/testify v1.12.1
)

require (
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)
