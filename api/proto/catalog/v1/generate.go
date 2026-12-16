// Package catalogv1 is the Go code generated from catalog.proto: the
// messages, the RecipeService server interface catalog implements, and the
// client other services use to call it.
//
// Don't edit the *.pb.go files. Change catalog.proto, then run
// `go generate ./api/...` with protoc, protoc-gen-go and protoc-gen-go-grpc
// installed (see the README).
package catalogv1

//go:generate protoc --proto_path=. --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative catalog.proto
