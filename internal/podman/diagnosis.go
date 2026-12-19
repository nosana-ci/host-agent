package podman

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

// Only known causes go to the console. A registry error can contain a signed URL,
// and a proxy can send a whole HTML page in place of a Podman error.
func requestFailure(path string, err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("podman %s timed out: %w", path, context.DeadlineExceeded)
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, ErrNotFound):
		return fmt.Errorf("podman %s returned HTTP 404 Not Found", path)
	case errors.Is(err, os.ErrNotExist):
		return errors.New("the Podman service socket is missing")
	case errors.Is(err, syscall.ECONNREFUSED):
		return errors.New("the Podman socket refused the connection")
	case errors.Is(err, os.ErrPermission):
		return errors.New("permission denied opening the Podman socket")
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET):
		return fmt.Errorf("podman closed the connection during %s", path)
	}
	if failure, ok := errors.AsType[*responseError](err); ok {
		return failure.diagnosis(path)
	}
	return fmt.Errorf("podman %s failed or returned an invalid response. Check nosana-host logs podman", path)
}

type responseError struct {
	code    int
	message string
}

func (e *responseError) Error() string {
	return fmt.Sprintf("podman: %s (HTTP %d)", e.message, e.code)
}

func (e *responseError) diagnosis(path string) error {
	msg := fmt.Sprintf("Podman %s returned HTTP %d %s", path, e.code, http.StatusText(e.code))
	if cause := knownCause(e.message); cause != "" && !strings.Contains(msg, cause) {
		msg += ". " + cause
	}
	return errors.New(msg)
}

// PullCause describes a failure reported inside a pull stream or by the node.
func PullCause(message string) string {
	if cause := knownCause(message); cause != "" {
		return cause
	}
	return "Check nosana-host logs podman for details"
}

func knownCause(message string) string {
	msg := strings.ToLower(message)
	switch {
	case strings.Contains(msg, "no space left on device"):
		return "There is no space left on the device. Check free space and inodes"
	case strings.Contains(msg, "read-only file system"):
		return "The filesystem is read-only"
	case strings.Contains(msg, "too many open files"):
		return "Too many files are open"
	case strings.Contains(msg, "no such host"):
		return "DNS lookup failed"
	case strings.Contains(msg, "x509:"):
		return "TLS certificate verification failed"
	case strings.Contains(msg, "unauthorized"):
		return "The registry refused authentication"
	case strings.Contains(msg, "toomanyrequests"), strings.Contains(msg, "too many requests"):
		return "The registry rate limit was reached"
	case strings.Contains(msg, "i/o timeout"), strings.Contains(msg, "context deadline exceeded"):
		return "The request timed out"
	}
	return reportedStatus(msg)
}

var statusCode = regexp.MustCompile(`\b[45][0-9]{2}\b`)

// Match a status label or standard reason phrase so an image tag or byte count
// alone cannot turn a pull error into an HTTP diagnosis.
func reportedStatus(msg string) string {
	for _, digits := range statusCode.FindAllString(msg, -1) {
		code, _ := strconv.Atoi(digits)
		reason := http.StatusText(code)
		if reason == "" {
			continue
		}
		for _, label := range []string{"http ", "status ", "status: ", "status code ", "statuscode:"} {
			if strings.Contains(msg, label+digits) {
				return "HTTP " + digits + " " + reason
			}
		}
		if msg == digits || strings.Contains(msg, digits+" "+strings.ToLower(reason)) {
			return "HTTP " + digits + " " + reason
		}
	}
	return ""
}
