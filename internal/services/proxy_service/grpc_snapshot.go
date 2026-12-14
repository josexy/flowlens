package proxyservice

import (
	"io"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
)

type fixedBodyReader struct {
	io.Reader
	io.Closer
}

// freeze caps readers opened after the observation lock was released.
// A short cache read degrades the snapshot without padding the missing bytes.
func (s *GRPCSnapshot) freeze(e *TrafficEntry, v *trafficBodyViewInner) {
	side := func(d grpcwire.Direction, m *HTTPMessage, reader *io.ReadCloser, size *int64, missing bool) {
		s.Unavailable[d] = missing || !harCurrentBodyAvailable(m, *reader != nil)
		n := s.Bytes[d]
		if *size < 0 || uint64(*size) < n || n > 0 && s.Unavailable[d] {
			s.Degraded = true
			return
		}
		if *reader != nil && uint64(*size) > n {
			*size = int64(n)
			*reader = &fixedBodyReader{io.LimitReader(*reader, *size), *reader}
		}
	}
	side(grpcwire.Request, e.Request, &v.RequestBodyReader, &v.RequestBodySize, v.RequestBodyUnavailable)
	side(grpcwire.Response, e.Response, &v.ResponseBodyReader, &v.ResponseBodySize, v.ResponseBodyUnavailable)
}
