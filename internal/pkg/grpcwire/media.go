// Package grpcwire interprets captured native gRPC bytes independently of
// the client transport and of the availability of a schema.
package grpcwire

import (
	"mime"
	"strings"
)

// Codec returns an empty string for non-native traffic, including gRPC-Web.
func Codec(contentType string) string {
	if len(contentType) < len("application/grpc") {
		return ""
	}
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	if media == "application/grpc" {
		return "proto"
	}
	suffix, _ := strings.CutPrefix(media, "application/grpc+")
	if suffix == media {
		return ""
	}
	return suffix
}

func Native(method string, major int, contentType string) bool {
	return major == 2 && method == "POST" && Codec(contentType) != ""
}
