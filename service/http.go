package service

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"

	"github.com/gin-gonic/gin"
)

func CloseResponseBodyGracefully(httpResponse *http.Response) {
	if httpResponse == nil || httpResponse.Body == nil {
		return
	}
	err := httpResponse.Body.Close()
	if err != nil {
		common.SysError(common.LogText("failed to close response body: %s", err.Error()))
	}
}

// CaptureUpstreamRequestID records the first recognized request ID from an
// upstream HTTP response. Prefer the immediate gateway's ID when it is present.
func CaptureUpstreamRequestID(c *gin.Context, headers http.Header) {
	for _, name := range [...]string{
		common.RequestIdKey, "X-Request-Id", "Request-Id", "X-Amzn-RequestId", "Apim-Request-Id",
	} {
		if id := upstreamRequestIDForLog(headers.Get(name)); id != "" {
			c.Set(common.UpstreamRequestIdKey, id)
			return
		}
	}
}

func upstreamRequestIDForLog(value string) string {
	id := strings.TrimSpace(value)
	// Keep IDs searchable as received; an oversized value cannot fit in the log column.
	if len(id) > 128 {
		return ""
	}
	return id
}

// ShouldCopyUpstreamHeader skips Content-Length (managed separately) and
// X-Oneapi-Request-Id (to preserve the local instance's ID). Copy-only paths
// can still capture a valid X-Oneapi-Request-Id for their logs.
func ShouldCopyUpstreamHeader(c *gin.Context, k string, v []string) bool {
	if strings.EqualFold(k, "Content-Length") {
		return false
	}
	if strings.EqualFold(k, common.RequestIdKey) {
		if c != nil && len(v) > 0 {
			if id := upstreamRequestIDForLog(v[0]); id != "" {
				c.Set(common.UpstreamRequestIdKey, id)
			}
		}
		return false
	}
	return true
}

func IOCopyBytesGracefully(c *gin.Context, src *http.Response, data []byte) {
	if c.Writer == nil {
		return
	}

	body := io.NopCloser(bytes.NewBuffer(data))

	// We shouldn't set the header before we parse the response body, because the parse part may fail.
	// And then we will have to send an error response, but in this case, the header has already been set.
	// So the httpClient will be confused by the response.
	// For example, Postman will report error, and we cannot check the response at all.
	if src != nil {
		for k, v := range src.Header {
			if !ShouldCopyUpstreamHeader(c, k, v) {
				continue
			}
			c.Writer.Header().Set(k, v[0])
		}
	}

	// set Content-Length header manually BEFORE calling WriteHeader
	c.Writer.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))

	// Write header with status code (this sends the headers)
	if src != nil {
		c.Writer.WriteHeader(src.StatusCode)
	} else {
		c.Writer.WriteHeader(http.StatusOK)
	}

	_, err := io.Copy(c.Writer, body)
	if err != nil {
		logger.LogError(c, common.LogText("failed to copy response body: %s", err.Error()))
	}
	c.Writer.Flush()
}
