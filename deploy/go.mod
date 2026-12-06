// There is no Go code in deploy/. This file marks it as a separate module so
// that `go test ./...` and `go vet ./...` in the repo root skip it; otherwise
// they trip over the Go template files inside node_modules/aws-cdk.
module github.com/jplein/restic-backup/deploy

go 1.27
