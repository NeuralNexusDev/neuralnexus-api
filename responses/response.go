package responses

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/goccy/go-json"
	"google.golang.org/protobuf/proto"
)

// -------------- Structs --------------

// ProtoEncoder -- Interface for encoding a struct as a protobuf message
// Useful for complex types that don't conform to auto-generated protobuf structs
type ProtoEncoder interface {
	ToProto() proto.Message
}

// -------------- Functions --------------

func acceptedType(r *http.Request) string {
	first, _, _ := strings.Cut(r.Header.Get("Accept"), ",")
	return strings.TrimSpace(first)
}

// SendStruct -- Send a struct as JSON, XML or Protobuf, or answer 406 when the first requested type cannot be produced
func SendStruct[T any](w http.ResponseWriter, r *http.Request, statusCode int, data T) {
	notAcceptable := func() {
		NewProblem(
			"about:blank",
			http.StatusNotAcceptable,
			"Not Acceptable",
			"Not acceptable",
			"https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/406",
		).sendJSON(w)
	}
	var content string
	var structBytes []byte
	switch acceptedType(r) {
	case "application/x-protobuf":
		var message proto.Message
		if pb, ok := any(data).(proto.Message); ok {
			message = pb
		} else if encoder, ok := any(data).(ProtoEncoder); ok {
			message = encoder.ToProto()
		} else {
			notAcceptable()
			return
		}
		var err error
		structBytes, err = proto.Marshal(message)
		if err != nil {
			notAcceptable()
			return
		}
		content = "application/x-protobuf"
	case "application/xml":
		var err error
		structBytes, err = xml.Marshal(data)
		if err != nil {
			notAcceptable()
			return
		}
		if len(structBytes) > 0 {
			content = "application/xml"
		}
	}
	if content == "" {
		content = "application/json"
		structBytes, _ = json.Marshal(data)
	}

	w.Header().Set("Content-Type", content)
	w.WriteHeader(statusCode)
	w.Write(structBytes)
}

const (
	maxBodyBytes           = 1 << 20
	msgBodyTooLarge        = "The request body is larger than 1 MiB."
	msgProtobufUnsupported = "This endpoint does not accept a protobuf body."
)

var (
	errBodyTooLarge        = errors.New("the request body is larger than the limit")
	errNullBody            = errors.New("the request body decoded to a nil pointer")
	errProtobufUnsupported = errors.New("the target type cannot be decoded from protobuf")
)

// DecodeStruct -- Decode a struct from JSON, XML or Protobuf
func DecodeStruct[T any](r *http.Request, data *T) error {
	if data == nil {
		panic("responses.DecodeStruct: data must be a non-nil pointer")
	}
	if r.ContentLength > maxBodyBytes {
		return errBodyTooLarge
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		return err
	}
	if len(b) > maxBodyBytes {
		return errBodyTooLarge
	}
	switch contentType := r.Header.Get("Content-Type"); contentType {
	case "application/x-protobuf":
		var message proto.Message
		if pb, ok := any(*data).(proto.Message); ok {
			message = pb
		} else if encoder, ok := any(*data).(ProtoEncoder); ok {
			message = encoder.ToProto()
		} else {
			return errProtobufUnsupported
		}
		err = proto.Unmarshal(b, message)
	case "application/xml":
		err = xml.NewDecoder(bytes.NewReader(b)).Decode(data)
	default:
		err = json.NewDecoder(bytes.NewReader(b)).Decode(data)
	}
	if err == nil {
		if v := reflect.ValueOf(*data); v.Kind() == reflect.Pointer && v.IsNil() {
			return errNullBody
		}
	}
	return err
}

// Success -- Send a success response as JSON or XML
func Success(w http.ResponseWriter, r *http.Request, message string) {
	if message == "" {
		message = "The request was successful."
	}
	w.Header().Set("Content-Type", "plain/text")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(message))
}

// StructOK -- Send a struct as a success response
func StructOK[T any](w http.ResponseWriter, r *http.Request, data T) {
	SendStruct(w, r, http.StatusOK, data)
}

// NoContent -- Send a no content response as JSON or XML
func NoContent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusNoContent)
	w.Write([]byte(""))
}

// BadRequest - Send and encode an invalid input problem
func BadRequest(w http.ResponseWriter, r *http.Request, message string) {
	if message == "" {
		message = "The request body is invalid."
	}
	NewProblem(
		"about:blank",
		http.StatusBadRequest,
		"Bad Request",
		message,
		"https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/400",
	).SendProblem(w, r)
}

// Unauthorized -- Send an UnauthorizedResponse as JSON or XML
func Unauthorized(w http.ResponseWriter, r *http.Request, message string) {
	if message == "" {
		message = "You must be logged in to access this resource."
	}
	NewProblem(
		"about:blank",
		http.StatusUnauthorized,
		"Unauthorized",
		message,
		"https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/401",
	).SendProblem(w, r)
}

// Forbidden -- Send a ForbiddenResponse as JSON or XML
func Forbidden(w http.ResponseWriter, r *http.Request, message string) {
	if message == "" {
		message = "You do not have permission to access this resource."
	}
	NewProblem(
		"about:blank",
		http.StatusForbidden,
		"Forbidden",
		message,
		"https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/403",
	).SendProblem(w, r)
}

// NotAcceptable -- Send a Not Acceptable response as JSON
func NotAcceptable(w http.ResponseWriter, r *http.Request, message string) {
 if message == "" {
  message = "This content type cannot be accepted"
 }
	NewProblem(
		"about:blank",
		http.StatusNotAcceptable,
		"Not Acceptable",
		message,
		"https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/406",
	).sendJSON(w)
}

// NotFound -- Send a NotFoundResponse as JSON or XML
func NotFound(w http.ResponseWriter, r *http.Request, message string) {
 NewNotFoundProblem(message).SendProblem(w, r)
}

// Conflict -- Send a ConflictResponse as JSON or XML
func Conflict(w http.ResponseWriter, r *http.Request, message string) {
	if message == "" {
		message = "The request conflicts with the current state of the resource."
	}
	NewProblem(
		"about:blank",
		http.StatusConflict,
		"Conflict",
		message,
		"https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/409",
	).SendProblem(w, r)
}

// UnsupportedMediaType -- Send a NotFoundResponse as JSON or XML
func UnsupportedMediaType(w http.ResponseWriter, r *http.Request, message string) {
	if message == "" {
		message = "The requested media type is not supported."
	}
	NewProblem(
		"about:blank",
		http.StatusUnsupportedMediaType,
		"Unsupported Media Type",
		message,
		"https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/415",
	).SendProblem(w, r)
}

// PayloadTooLarge -- Send a PayloadTooLargeResponse as JSON or XML
func PayloadTooLarge(w http.ResponseWriter, r *http.Request, message string) {
	if message == "" {
		message = "The request body is too large."
	}
	NewProblem(
		"about:blank",
		http.StatusRequestEntityTooLarge,
		"Payload Too Large",
		message,
		"https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/413",
	).SendProblem(w, r)
}

// DecodeError -- Answer an error from DecodeStruct with a 413, 415 or 400 problem
func DecodeError(w http.ResponseWriter, r *http.Request, err error, message string) {
	switch err {
	case errBodyTooLarge:
		PayloadTooLarge(w, r, msgBodyTooLarge)
	case errProtobufUnsupported:
		UnsupportedMediaType(w, r, msgProtobufUnsupported)
	default:
		BadRequest(w, r, message)
	}
}

// TooManyRequests -- Send a TooManyRequestsResponse as JSON or XML
func TooManyRequests(w http.ResponseWriter, r *http.Request, retryAfter int, message string) {
	if message == "" {
		message = "You have made too many requests in a short period of time."
	}
	after := time.Now().Add(time.Duration(retryAfter) * time.Second)
	w.Header().Set("Retry-After", after.UTC().Format(http.TimeFormat))
	NewProblem(
		"about:blank",
		http.StatusTooManyRequests,
		"Too Many Requests",
		message,
		"https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/429",
	).SendProblem(w, r)
}

// InternalServerError -- Send an InternalServerErrorResponse as JSON or XML
func InternalServerError(w http.ResponseWriter, r *http.Request, message string) {
	if message == "" {
		message = "An internal server error occurred."
	}
	NewProblem(
		"about:blank",
		http.StatusInternalServerError,
		"Internal Server Error",
		message,
		"https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/500",
	).SendProblem(w, r)
}

// BadGateway -- Send an BadGatewayResponse as JSON or XML
func BadGateway(w http.ResponseWriter, r *http.Request, message string) {
	if message == "" {
		message = "Failed to reach backend service"
	}
	NewProblem(
		"about:blank",
		http.StatusBadGateway,
		"Bad Gateway",
		message,
		"https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/502",
	).SendProblem(w, r)
}
