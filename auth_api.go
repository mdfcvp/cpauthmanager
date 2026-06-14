package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ─── Auth Management Config ───────────────────────────────────────────────────

// AuthMgmtBaseURL is the base URL for the IdentityServer management API.
// It is the same server that issues tokens, but the /api/* paths are the admin API.
const DefaultAuthMgmtBaseURL = "https://cpauthentication-qa.civicplus.com"

// DefaultAuthMgmtScope is a reasonable default set of management scopes.
const DefaultAuthMgmtScope = "get_clients create_client update_client delete_client get_api_scopes create_api_scope update_api_scope delete_api_scope get_api_resources create_api_resource update_api_resource delete_api_resource get_roles create_role update_role delete_role get_users"

// ─── Domain Types ─────────────────────────────────────────────────────────────

type ClientSummary struct {
	ClientId          string   `json:"clientId"`
	ClientName        string   `json:"clientName"`
	Description       string   `json:"description"`
	Enabled           bool     `json:"enabled"`
	AllowedGrantTypes []string `json:"allowedGrantTypes"`
	AllowedScopes     []string `json:"allowedScopes"`
}

type ClientDto struct {
	Id                             int                `json:"id"`
	ClientId                       string             `json:"clientId"`
	ClientName                     string             `json:"clientName"`
	Description                    string             `json:"description"`
	Enabled                        bool               `json:"enabled"`
	ClientUri                      string             `json:"clientUri,omitempty"`
	LogoUri                        string             `json:"logoUri,omitempty"`
	RequireConsent                 bool               `json:"requireConsent"`
	AllowRememberConsent           bool               `json:"allowRememberConsent"`
	AllowedGrantTypes              []string           `json:"allowedGrantTypes"`
	RequirePkce                    bool               `json:"requirePkce"`
	AllowPlainTextPkce             bool               `json:"allowPlainTextPkce"`
	AllowAccessTokensViaBrowser    bool               `json:"allowAccessTokensViaBrowser"`
	RedirectUris                   []string           `json:"redirectUris"`
	PostLogoutRedirectUris         []string           `json:"postLogoutRedirectUris"`
	AllowedScopes                  []string           `json:"allowedScopes"`
	AllowOfflineAccess             bool               `json:"allowOfflineAccess"`
	IdentityTokenLifetime          int                `json:"identityTokenLifetime"`
	AccessTokenLifetime            int                `json:"accessTokenLifetime"`
	AuthorizationCodeLifetime      int                `json:"authorizationCodeLifetime"`
	AbsoluteRefreshTokenLifetime   int                `json:"absoluteRefreshTokenLifetime"`
	SlidingRefreshTokenLifetime    int                `json:"slidingRefreshTokenLifetime"`
	RefreshTokenUsage              int                `json:"refreshTokenUsage"`
	RefreshTokenExpiration         int                `json:"refreshTokenExpiration"`
	AccessTokenType                int                `json:"accessTokenType"`
	EnableLocalLogin               bool               `json:"enableLocalLogin"`
	AlwaysSendClientClaims         bool               `json:"alwaysSendClientClaims"`
	AlwaysIncludeUserClaimsInIdToken bool             `json:"alwaysIncludeUserClaimsInIdToken"`
	ClientClaimsPrefix             string             `json:"clientClaimsPrefix"`
	Secrets                        []AuthSecretDto    `json:"secrets"`
	Properties                     []AuthPropertyDto  `json:"properties"`
	Claims                         []AuthClaimDto     `json:"claims"`
}

type AuthSecretDto struct {
	Id          int    `json:"id"`
	Value       string `json:"value"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Expiration  string `json:"expiration"`
}

type AuthPropertyDto struct {
	Id    int    `json:"id"`
	Key   string `json:"key"`
	Value string `json:"value"`
}

type AuthClaimDto struct {
	Id    int    `json:"id"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

type ApiScopeDto struct {
	Id                      int    `json:"id"`
	Name                    string `json:"name"`
	DisplayName             string `json:"displayName"`
	Description             string `json:"description"`
	Enabled                 bool   `json:"enabled"`
	ShowInDiscoveryDocument bool   `json:"showInDiscoveryDocument"`
	Required                bool   `json:"required"`
	Emphasize               bool   `json:"emphasize"`
}

type ApiResourceDto struct {
	Id                      int    `json:"id"`
	Name                    string `json:"name"`
	DisplayName             string `json:"displayName"`
	Description             string `json:"description"`
	Enabled                 bool   `json:"enabled"`
	ShowInDiscoveryDocument bool   `json:"showInDiscoveryDocument"`
}

type AuthRoleDto struct {
	Id          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ─── Paged response helper ────────────────────────────────────────────────────

const defaultPageSize = 25

type PagedResult[T any] struct {
	Items      []T
	TotalCount int
}

func unmarshalPaged[T any](b []byte) (PagedResult[T], error) {
	// Check first non-whitespace byte to distinguish array vs object
	for _, c := range b {
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			continue
		}
		if c == '[' {
			// Direct array response
			var items []T
			if err := json.Unmarshal(b, &items); err != nil {
				return PagedResult[T]{}, err
			}
			return PagedResult[T]{Items: items, TotalCount: len(items)}, nil
		}
		break
	}

	// Object response — decode into a raw map so we can handle any field naming convention
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return PagedResult[T]{}, err
	}

	// Extract total count (try several known field names)
	var totalCount int
	for _, field := range []string{"totalCount", "total", "count", "totalItems"} {
		if v, ok := raw[field]; ok {
			_ = json.Unmarshal(v, &totalCount)
			if totalCount > 0 {
				break
			}
		}
	}

	// Find the items array (try several known field names, then any array field)
	var items []T
	for _, field := range []string{"items", "clients", "apiScopes", "apiResources", "roles", "data", "results"} {
		if v, ok := raw[field]; ok {
			if err := json.Unmarshal(v, &items); err == nil {
				if totalCount == 0 {
					totalCount = len(items)
				}
				return PagedResult[T]{Items: items, TotalCount: totalCount}, nil
			}
		}
	}
	// Last resort: use the first field that is a JSON array
	for _, v := range raw {
		if len(v) > 0 && v[0] == '[' {
			if err := json.Unmarshal(v, &items); err == nil {
				if totalCount == 0 {
					totalCount = len(items)
				}
				return PagedResult[T]{Items: items, TotalCount: totalCount}, nil
			}
		}
	}

	return PagedResult[T]{Items: []T{}, TotalCount: 0}, nil
}

// unmarshalList is kept for simple cases where total count isn't needed.
func unmarshalList[T any](b []byte) ([]T, error) {
	r, err := unmarshalPaged[T](b)
	return r.Items, err
}

// ─── Auth Management API Methods ──────────────────────────────────────────────

// ListClients searches clients with pagination. page is 1-based.
func (c *APIClient) ListClients(search string, page int) (PagedResult[ClientSummary], error) {
	if page < 1 {
		page = 1
	}
	path := fmt.Sprintf("/api/Client?page=%d&pageSize=%d", page, defaultPageSize)
	if search != "" {
		path += "&search=" + search
	}
	b, status, err := c.do("GET", path, nil)
	if err != nil {
		return PagedResult[ClientSummary]{}, err
	}
	if status != 200 {
		return PagedResult[ClientSummary]{}, apiError(status, b)
	}
	return unmarshalPaged[ClientSummary](b)
}

// GetClient returns the full client detail by clientId string.
func (c *APIClient) GetClient(clientId string) (*ClientDto, error) {
	b, status, err := c.do("GET", "/api/Client/"+clientId, nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, apiError(status, b)
	}
	var client ClientDto
	if err := json.Unmarshal(b, &client); err != nil {
		return nil, err
	}
	return &client, nil
}

// CreateClient creates a new client.
func (c *APIClient) CreateClient(dto ClientDto) (*ClientDto, error) {
	b, status, err := c.do("POST", "/api/Client", dto)
	if err != nil {
		return nil, err
	}
	if status != 200 && status != 201 {
		return nil, apiError(status, b)
	}
	var result ClientDto
	if err := json.Unmarshal(b, &result); err != nil {
		// Some APIs return just the id or empty; treat as success
		return &dto, nil
	}
	return &result, nil
}

// UpdateClient updates an existing client (PUT). Secrets must be nil/empty.
func (c *APIClient) UpdateClient(dto ClientDto) error {
	dto.Secrets = nil    // API rejects PUT if secrets are present
	dto.Claims = nil     // same pattern — clear write-only sub-resources
	b, status, err := c.do("PUT", "/api/Client", dto)
	if err != nil {
		return err
	}
	if status != 200 && status != 204 {
		return apiError(status, b)
	}
	return nil
}

// DeleteClient deletes a client by its clientId string.
func (c *APIClient) DeleteClient(clientId string) error {
	_, status, err := c.do("DELETE", "/api/Client/"+clientId, nil)
	if err != nil {
		return err
	}
	if status != 200 && status != 204 {
		return fmt.Errorf("delete client failed: status %d", status)
	}
	return nil
}

// AddScopeToClient fetches the full client and adds a scope, then PUTs it back.
func (c *APIClient) AddScopeToClient(clientId, scope string) error {
	client, err := c.GetClient(clientId)
	if err != nil {
		return err
	}
	for _, s := range client.AllowedScopes {
		if s == scope {
			return nil // already has it
		}
	}
	client.AllowedScopes = append(client.AllowedScopes, scope)
	return c.UpdateClient(*client)
}

// RemoveScopeFromClient fetches the full client and removes a scope, then PUTs it back.
func (c *APIClient) RemoveScopeFromClient(clientId, scope string) error {
	client, err := c.GetClient(clientId)
	if err != nil {
		return err
	}
	newScopes := make([]string, 0, len(client.AllowedScopes))
	for _, s := range client.AllowedScopes {
		if s != scope {
			newScopes = append(newScopes, s)
		}
	}
	client.AllowedScopes = newScopes
	return c.UpdateClient(*client)
}

// AddClientSecret adds a secret to a client. Returns the new secret's database ID.
func (c *APIClient) AddClientSecret(clientId string, secret AuthSecretDto) (int, error) {
	b, status, err := c.do("POST", "/api/Client/"+clientId+"/Secrets", secret)
	if err != nil {
		return 0, err
	}
	if status != 200 && status != 201 {
		return 0, apiError(status, b)
	}
	var id int
	_ = json.Unmarshal(b, &id)
	return id, nil
}

// DeleteClientSecret deletes a client secret by its database int ID.
func (c *APIClient) DeleteClientSecret(secretId int) error {
	_, status, err := c.do("DELETE", fmt.Sprintf("/api/Client/Secrets/%d", secretId), nil)
	if err != nil {
		return err
	}
	if status != 200 && status != 204 {
		return fmt.Errorf("delete secret failed: status %d", status)
	}
	return nil
}

// ─── API Scopes ───────────────────────────────────────────────────────────────

func (c *APIClient) ListApiScopes(search string, page int) (PagedResult[ApiScopeDto], error) {
	if page < 1 {
		page = 1
	}
	path := fmt.Sprintf("/api/ApiScopes?page=%d&pageSize=%d", page, defaultPageSize)
	if search != "" {
		path += "&search=" + search
	}
	b, status, err := c.do("GET", path, nil)
	if err != nil {
		return PagedResult[ApiScopeDto]{}, err
	}
	if status != 200 {
		return PagedResult[ApiScopeDto]{}, apiError(status, b)
	}
	return unmarshalPaged[ApiScopeDto](b)
}

func (c *APIClient) GetApiScope(id int) (*ApiScopeDto, error) {
	b, status, err := c.do("GET", fmt.Sprintf("/api/ApiScopes/%d", id), nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, apiError(status, b)
	}
	var scope ApiScopeDto
	if err := json.Unmarshal(b, &scope); err != nil {
		return nil, err
	}
	return &scope, nil
}

func (c *APIClient) CreateApiScope(dto ApiScopeDto) (*ApiScopeDto, error) {
	b, status, err := c.do("POST", "/api/ApiScopes", dto)
	if err != nil {
		return nil, err
	}
	if status != 200 && status != 201 {
		return nil, apiError(status, b)
	}
	var result ApiScopeDto
	if err := json.Unmarshal(b, &result); err != nil {
		return &dto, nil
	}
	return &result, nil
}

func (c *APIClient) DeleteApiScope(id int) error {
	_, status, err := c.do("DELETE", fmt.Sprintf("/api/ApiScopes/%d", id), nil)
	if err != nil {
		return err
	}
	if status != 200 && status != 204 {
		return fmt.Errorf("delete scope failed: status %d", status)
	}
	return nil
}

// ─── API Resources ────────────────────────────────────────────────────────────

func (c *APIClient) ListApiResources(search string, page int) (PagedResult[ApiResourceDto], error) {
	if page < 1 {
		page = 1
	}
	path := fmt.Sprintf("/api/ApiResources?page=%d&pageSize=%d", page, defaultPageSize)
	if search != "" {
		path += "&searchText=" + search
	}
	b, status, err := c.do("GET", path, nil)
	if err != nil {
		return PagedResult[ApiResourceDto]{}, err
	}
	if status != 200 {
		return PagedResult[ApiResourceDto]{}, apiError(status, b)
	}
	return unmarshalPaged[ApiResourceDto](b)
}

func (c *APIClient) CreateApiResource(dto ApiResourceDto) (*ApiResourceDto, error) {
	b, status, err := c.do("POST", "/api/ApiResources", dto)
	if err != nil {
		return nil, err
	}
	if status != 200 && status != 201 {
		return nil, apiError(status, b)
	}
	var result ApiResourceDto
	if err := json.Unmarshal(b, &result); err != nil {
		return &dto, nil
	}
	return &result, nil
}

func (c *APIClient) DeleteApiResource(id int) error {
	_, status, err := c.do("DELETE", fmt.Sprintf("/api/ApiResources/%d", id), nil)
	if err != nil {
		return err
	}
	if status != 200 && status != 204 {
		return fmt.Errorf("delete resource failed: status %d", status)
	}
	return nil
}

// ─── Roles ────────────────────────────────────────────────────────────────────

func (c *APIClient) ListRoles(search string, page int) (PagedResult[AuthRoleDto], error) {
	if page < 1 {
		page = 1
	}
	path := fmt.Sprintf("/api/Roles?page=%d&pageSize=%d", page, defaultPageSize)
	if search != "" {
		path += "&searchText=" + search
	}
	b, status, err := c.do("GET", path, nil)
	if err != nil {
		return PagedResult[AuthRoleDto]{}, err
	}
	if status != 200 {
		return PagedResult[AuthRoleDto]{}, apiError(status, b)
	}
	return unmarshalPaged[AuthRoleDto](b)
}

func (c *APIClient) CreateRole(dto AuthRoleDto) (*AuthRoleDto, error) {
	b, status, err := c.do("POST", "/api/Roles", dto)
	if err != nil {
		return nil, err
	}
	if status != 200 && status != 201 {
		return nil, apiError(status, b)
	}
	var result AuthRoleDto
	if err := json.Unmarshal(b, &result); err != nil {
		return &dto, nil
	}
	return &result, nil
}

func (c *APIClient) DeleteRole(id string) error {
	_, status, err := c.do("DELETE", "/api/Roles/"+id, nil)
	if err != nil {
		return err
	}
	if status != 200 && status != 204 {
		return fmt.Errorf("delete role failed: status %d", status)
	}
	return nil
}

// ─── Helpers ──────────────────────────────────────────────────────────────────

func joinStrings(ss []string) string {
	return strings.Join(ss, ", ")
}

func boolStr(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func intStr(n int) string {
	if n == 0 {
		return "—"
	}
	return fmt.Sprintf("%d", n)
}
