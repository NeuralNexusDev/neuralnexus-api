package responses

import (
	"encoding/xml"
	"net/http"

	"github.com/NeuralNexusDev/neuralnexus-api/modules/proto/problempb"
	"github.com/goccy/go-json"
	"google.golang.org/protobuf/proto"
)

// -------------- Structs --------------

// Problem -- Defined by https://www.rfc-editor.org/rfc/rfc9457.html#section-3
type Problem struct {
	*problempb.Problem
}

// NewProblem -- Create a new Problem
func NewProblem(Type string, Status int, Title string, Detail string, Instance string) *Problem {
	return &Problem{
		&problempb.Problem{
			Type:     Type,
			Status:   int32(Status),
			Title:    Title,
			Detail:   Detail,
			Instance: Instance,
		},
	}
}

// NewNotFoundProblem -- Create the Problem that NotFound sends
func NewNotFoundProblem(message string) *Problem {
	if message == "" {
		message = "The requested resource could not be found."
	}
	return NewProblem(
		"about:blank",
		http.StatusNotFound,
		"Not Found",
		message,
		"https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/404",
	)
}

// SendProblemStruct -- Send data, a struct that embeds the Problem and adds extension members, as JSON or XML; Protobuf output carries the Problem members only
func SendProblemStruct[T any](w http.ResponseWriter, r *http.Request, problem *Problem, data T) {
	accept := acceptedType(r)
	if accept == "application/x-protobuf" {
		problem.SendProblem(w, r)
		return
	}
	var content string
	var structBytes []byte
	if accept == "application/xml" {
		var err error
		structBytes, err = xml.Marshal(data)
		if err == nil && len(structBytes) > 0 {
			content = "application/problem+xml"
		}
	}
	if content == "" {
		content = "application/problem+json"
		structBytes, _ = json.Marshal(data)
	}
	w.Header().Set("Content-Type", content)
	w.WriteHeader(int(problem.Status))
	w.Write(structBytes)
}

// SendProblem -- Send a Problem as JSON, XML or Protobuf
func (problem *Problem) SendProblem(w http.ResponseWriter, r *http.Request) {
	var content string
	var structBytes []byte
	var err error
	switch acceptedType(r) {
	case "application/x-protobuf":
		structBytes, err = proto.Marshal(problem)
		if err == nil {
			content = "application/problem+x-protobuf"
		}
	case "application/xml":
		structBytes, err = xml.Marshal(problem)
		if err == nil && len(structBytes) > 0 {
			content = "application/problem+xml"
		}
	}
	if content == "" {
		problem.sendJSON(w)
		return
	}
	w.Header().Set("Content-Type", content)
	w.WriteHeader(int(problem.Status))
	w.Write(structBytes)
}

func (problem *Problem) sendJSON(w http.ResponseWriter) {
	structBytes, _ := json.Marshal(problem)
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(int(problem.Status))
	w.Write(structBytes)
}
