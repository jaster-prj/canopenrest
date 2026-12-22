package canopenrest

import _ "embed"

// openapiYAML is the source OpenAPI document. Serving it directly preserves
// the declared order of request-body media types for Swagger UI.
//
//go:embed openapi.yaml
var openapiYAML []byte

// GetOpenAPIYAML returns the source OpenAPI document without re-serialization.
func GetOpenAPIYAML() []byte {
	return openapiYAML
}
