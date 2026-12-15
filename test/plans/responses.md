# Test plan: responses

## response.go

| ID | Function | Scenario Type | Scenario | Precondition | Expected Result | Priority | Notes |
|----|----------|---------------|----------|---------------|------------------|----------|-------|
| RR-01 | TooManyRequests | Edge Case | Retry-After is sent with a retry delay of 60 seconds | retry delay of 60 seconds | Status 429; the `Retry-After` header is an HTTP date in GMT about 60 seconds after the call | P2 |  |
| RR-06 | DecodeStruct | Edge Case | Protobuf body with no declared length | a protobuf string message sent with content type `application/x-protobuf` | Decodes with no error and the value intact | P1 |  |
| RR-08 | DecodeStruct | Error Path | A declared length of about a terabyte, for JSON, XML and protobuf | Small body, huge declared length | Returns an error that is answered with 413 and the detail "The request body is larger than 1 MiB." in each case | P1 |  |
| RR-09 | DecodeStruct | Error Path | No declared length and a body one byte over the 1 MiB limit | no declared length | Returns an error that is answered with 413 and the detail "The request body is larger than 1 MiB." | P1 |  |
| RR-10 | DecodeStruct | Edge Case | Body of exactly 1 MiB | JSON string value sized to the limit, no declared length | Decodes with no error | P2 |  |
| RR-11 | DecodeStruct | Error Path | The body read fails | The body fails on the first read | Returns an error that wraps the read error; no panic | P1 |  |
| RR-12 | DecodeStruct | Error Path | JSON `null` into a pointer target | a nil pointer target; bodies `null` and `{}` | `null` returns an error that is answered with 400 and the caller's message; `{}` decodes and the pointer is non-nil | P1 |  |
| RR-13 | DecodeStruct | Error Path | Protobuf content type into a type that cannot be decoded as protobuf | Plain struct | Returns an error that is answered with 415 and the detail "This endpoint does not accept a protobuf body." | P1 |  |
| RR-14 | DecodeStruct | Happy Path | Ordinary JSON and XML bodies, and malformed JSON | Small valid bodies; `{"a":` | Valid bodies decode with no error; malformed JSON returns an error and does not panic | P1 |  |
| RR-15 | DecodeStruct | Error Path | No target to decode into | a nil target | Panics with a non-empty string message | P2 |  |
| RR-16 | SendStruct | Edge Case | first Accept value is none of the two special types: no header, empty, `Accept: */*`, `Accept: application/json`, `Accept: text/html`, `Accept: Application/XML`, `Accept: application/xml;q=0.9` | a plain struct, status 200 | Status 200, `Content-Type: application/json` and the JSON body | P1 |  |
| RR-17 | SendStruct | Edge Case | XML is the first requested value, alone, in a list and with spaces around it | `Accept: application/xml`, `Accept: application/xml, application/json`, `Accept:  application/xml ,text/html` | Status 200, `Content-Type: application/xml` and an XML body | P1 |  |
| RR-18 | SendStruct | Edge Case | Protobuf is the first requested value for a proto message, a ProtoEncoder and a list | `wrapperspb.String("hello")`, an encoder payload, `Accept: application/x-protobuf, application/json` | Status 200, `Content-Type: application/x-protobuf` and a body that decodes to the value | P1 |  |
| RR-19 | SendStruct | Error Path | Protobuf is requested for a plain struct | `Accept: application/x-protobuf`, passed status 200 and 201 | Status 406, `Content-Type: application/problem+json` and the body members `type` about:blank, `status` 406, `title` "Not Acceptable", `detail` "Not acceptable" and `instance` the MDN 406 URL, none of the payload | P1 |  |
| RR-20 | SendStruct | Error Path | XML is requested for a struct with a map field | `Accept: application/xml` | Answers as RR-19 | P1 |  |
| RR-21 | SendStruct | Edge Case | XML is requested and the XML marshal returns no bytes | an empty slice and a nil pointer, `Accept: application/xml`, passed status 201 | Status 201, `Content-Type: application/json` and the JSON body an empty JSON array or null | P2 |  |
| RR-22 | BadRequest | Edge Case | The problem format follows the first Accept value | no header, `Accept: */*`, `Accept: text/html`, `Accept: application/xml, application/json`, `Accept: application/x-protobuf, application/json` | Status 400 with `Content-Type: application/problem+json` for the first three, `Content-Type: application/problem+xml` for the list with XML first and `Content-Type: application/problem+x-protobuf` for the list with protobuf first | P1 |  |
| RR-23 | BadRequest | Error Path | The protobuf marshal fails | message `"bad\xff"`, `Accept: application/x-protobuf` | Status 400, `Content-Type: application/problem+json` and a JSON body | P2 |  |

## problem.go

| ID | Function | Scenario Type | Scenario | Precondition | Expected Result | Priority | Notes |
|----|----------|---------------|----------|---------------|------------------|----------|-------|
| RR-02 | SendProblemStruct | Happy Path | a struct embedding a Problem plus a host and a port is sent with no `Accept` header | NotFound problem with host `"example.com"` and port 25565 | Status 404, `Content-Type: application/problem+json`, and the JSON body carries `status`, `title`, `detail` together with the host and the port | P1 |  |
| RR-03 | SendProblemStruct | Edge Case | `Accept: application/xml` | same struct | `Content-Type: application/problem+xml` and the XML body has a root element named Problem carrying the host and port elements | P2 |  |
| RR-04 | SendProblemStruct | Edge Case | `Accept: application/x-protobuf` | same struct | Status 404, `Content-Type: application/problem+x-protobuf`, and the body decodes as the plain Problem message with its status and detail | P2 |  |
| RR-24 | SendProblemStruct | Error Path | XML is requested and the XML marshal fails or returns no bytes | data with a map member; data that is a nil pointer; `Accept: application/xml` | Status 404, `Content-Type: application/problem+json` and the JSON of the data, never 406 | P2 |  |
