// Package ocds exposes repository-level assets that the single binary embeds.
//
// The OpenAPI contract lives at the repository root so it is easy to find,
// edit, and open in Swagger Editor/Redoc. This package embeds that exact file
// at build time; there is no second copy to keep in sync.
package ocds

import _ "embed"

// OpenAPISpec is the checked-in API contract (OpenAPI 3.0.3 YAML).
//
//go:embed openapi.yaml
var OpenAPISpec []byte
