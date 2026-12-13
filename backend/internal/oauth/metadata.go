package oauth

import (
	"net/http"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// protectedResource answers GET /.well-known/oauth-protected-resource and
// its /mcp path form (RFC 9728).
func (s *Service) protectedResource(w http.ResponseWriter, _ *http.Request) error {
	discoveryHeaders(w)
	return httpx.JSON(w, http.StatusOK, map[string]any{
		"resource":                 s.resource,
		"authorization_servers":    []string{s.issuer},
		"scopes_supported":         AllScopes,
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "Kourassa",
	})
}

// authorizationServer answers GET /.well-known/oauth-authorization-server
// (RFC 8414).
func (s *Service) authorizationServer(w http.ResponseWriter, _ *http.Request) error {
	discoveryHeaders(w)
	auths := []string{"none", "client_secret_post"}
	return httpx.JSON(w, http.StatusOK, map[string]any{
		"issuer":                                         s.issuer,
		"authorization_endpoint":                         s.issuer + PathAuthorize,
		"token_endpoint":                                 s.issuer + PathToken,
		"registration_endpoint":                          s.issuer + PathRegister,
		"revocation_endpoint":                            s.issuer + PathRevoke,
		"scopes_supported":                               AllScopes,
		"response_types_supported":                       []string{"code"},
		"response_modes_supported":                       []string{"query"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          auths,
		"revocation_endpoint_auth_methods_supported":     auths,
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
	})
}

// discoveryHeaders: public documents, readable from a browser-based client
// (no credentials), cached briefly.
func discoveryHeaders(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=300")
}
