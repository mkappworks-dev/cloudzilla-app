package storage

import (
	"context"
	"net/url"

	"github.com/aws/smithy-go/middleware"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

const gcsHost = "storage.googleapis.com"

func isGCS(endpoint string) bool {
	u, err := url.Parse(endpoint)
	return err == nil && u.Hostname() == gcsHost
}

type acceptEncodingKey struct{}

// unsignAcceptEncoding keeps Accept-Encoding out of the signature: GCS rewrites
// the header in transit and answers SignatureDoesNotMatch
// (aws-sdk-go-v2#1816). It is put back after signing, or Go's transport would
// add its own gzip and decompress objects.
func unsignAcceptEncoding(stack *middleware.Stack) error {
	remove := middleware.FinalizeMiddlewareFunc("GCSRemoveAcceptEncoding", func(
		ctx context.Context, in middleware.FinalizeInput, next middleware.FinalizeHandler,
	) (middleware.FinalizeOutput, middleware.Metadata, error) {
		if req, ok := in.Request.(*smithyhttp.Request); ok {
			ctx = middleware.WithStackValue(ctx, acceptEncodingKey{}, req.Header.Get("Accept-Encoding"))
			req.Header.Del("Accept-Encoding")
		}
		return next.HandleFinalize(ctx, in)
	})
	restore := middleware.FinalizeMiddlewareFunc("GCSRestoreAcceptEncoding", func(
		ctx context.Context, in middleware.FinalizeInput, next middleware.FinalizeHandler,
	) (middleware.FinalizeOutput, middleware.Metadata, error) {
		req, ok := in.Request.(*smithyhttp.Request)
		if v, _ := middleware.GetStackValue(ctx, acceptEncodingKey{}).(string); ok && v != "" {
			req.Header.Set("Accept-Encoding", v)
		}
		return next.HandleFinalize(ctx, in)
	})
	if err := stack.Finalize.Insert(remove, "Signing", middleware.Before); err != nil {
		return err
	}
	return stack.Finalize.Insert(restore, "Signing", middleware.After)
}
