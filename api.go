package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ─── Config ──────────────────────────────────────────────────────────────────

type Config struct {
	BaseURL         string `json:"base_url"`
	AuthURL         string `json:"auth_url"`
	ClientID        string `json:"client_id"`
	ClientSecret    string `json:"client_secret"`
	Scope           string `json:"scope"`
	AuthMgmtBaseURL string `json:"auth_mgmt_base_url"`
	AuthMgmtScope   string `json:"auth_mgmt_scope"`
}

func DefaultConfig() Config {
	return Config{
		BaseURL:         "https://account-qa.civicplus.com",
		AuthURL:         "https://cpauthentication-qa.civicplus.com/connect/token",
		Scope:           "account.api",
		AuthMgmtBaseURL: "https://cpauthentication-qa.civicplus.com",
		AuthMgmtScope:   DefaultAuthMgmtScope,
	}
}

// ─── API Client ───────────────────────────────────────────────────────────────

type APIClient struct {
	config      Config
	httpClient  *http.Client
	accessToken string
	tokenExpiry time.Time
}

func NewAPIClient(cfg Config) *APIClient {
	return &APIClient{
		config:     cfg,
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *APIClient) getToken() error {
	if c.accessToken != "" && time.Now().Before(c.tokenExpiry) {
		return nil
	}
	data := url.Values{}
	data.Set("grant_type", "client_credentials")
	data.Set("client_id", c.config.ClientID)
	data.Set("client_secret", c.config.ClientSecret)
	data.Set("scope", c.config.Scope)

	req, err := http.NewRequest("POST", c.config.AuthURL, strings.NewReader(data.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("token request failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("token error %d: %s", resp.StatusCode, string(body))
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tok); err != nil {
		return fmt.Errorf("token parse: %w", err)
	}
	c.accessToken = tok.AccessToken
	c.tokenExpiry = time.Now().Add(time.Duration(tok.ExpiresIn-30) * time.Second)
	return nil
}

func (c *APIClient) do(method, path string, body interface{}) ([]byte, int, error) {
	if err := c.getToken(); err != nil {
		return nil, 0, err
	}
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reqBody = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.config.BaseURL+path, reqBody)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return b, resp.StatusCode, nil
}

// ─── Response envelope ────────────────────────────────────────────────────────

type Envelope[T any] struct {
	Result        *T     `json:"result"`
	TimeGenerated string `json:"timeGenerated"`
}

type EnvelopeList[T any] struct {
	Result        []T    `json:"result"`
	TimeGenerated string `json:"timeGenerated"`
}

// ─── Domain types ─────────────────────────────────────────────────────────────

type UserInfoResponse struct {
	UserID         string           `json:"userId"`
	Email          string           `json:"email"`
	FirstName      string           `json:"firstName"`
	LastName       string           `json:"lastName"`
	DateOfBirth    string           `json:"dateOfBirth"`
	WrittenLanguage string          `json:"writtenLanguage"`
	SpokenLanguage string           `json:"spokenLanguage"`
	Timezone       string           `json:"timezone"`
	LastModified   string           `json:"lastModified"`
	JobInfo        *JobInfoResponse `json:"jobInfo"`
}

type JobInfoResponse struct {
	DepartmentName string `json:"departmentName"`
	FocusAreaName  string `json:"focusAreaName"`
}

type TokenDtoResponse struct {
	Key         string `json:"key"`
	SubjectID   string `json:"subjectId"`
	Description string `json:"description"`
	CreatedDate string `json:"createdDate"`
	Expiration  string `json:"expiration"`
}

type PhoneNumberResponse struct {
	ID              string `json:"id"`
	Number          string `json:"number"`
	CountryCode     string `json:"countryCode"`
	Label           string `json:"label"`
	AllowSMS        bool   `json:"allowSms"`
	AllowVoice      bool   `json:"allowVoice"`
	IsDefaultNumber bool   `json:"isDefaultNumber"`
}

type AddressResponse struct {
	ID                 string `json:"id"`
	Label              string `json:"label"`
	Address1           string `json:"address1"`
	Address2           string `json:"address2"`
	City               string `json:"city"`
	GoverningDistrict  string `json:"governingDistrict"`
	PostalArea         string `json:"postalArea"`
	Country            string `json:"country"`
	IsShippingAddress  bool   `json:"isShippingAddress"`
	FullAddress        string `json:"fullAddress"`
}

type AgreementResponse struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Version  int    `json:"version"`
	IsLatest bool   `json:"isLatest"`
	Created  string `json:"created"`
}

type UserHistoryResponse struct {
	ID        string          `json:"id"`
	Created   string          `json:"created"`
	OldValues *HistoryPayload `json:"oldValues"`
	NewValues *HistoryPayload `json:"newValues"`
}

type HistoryPayload struct {
	DateOfBirth           string `json:"dateOfBirth"`
	WrittenLanguage       string `json:"writtenLanguage"`
	SpokenLanguage        string `json:"spokenLanguage"`
	Timezone              string `json:"timezone"`
	PhoneNumbers          string `json:"phoneNumbers"`
	Addresses             string `json:"addresses"`
	DownloadedPersonalData string `json:"downloadedPersonalData"`
	LastPasswordChange    string `json:"lastPasswordChange"`
}

// ─── API calls ────────────────────────────────────────────────────────────────

func (c *APIClient) GetUserInfo() (*UserInfoResponse, error) {
	b, status, err := c.do("GET", "/api/account/userInfo", nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, apiError(status, b)
	}
	var env Envelope[UserInfoResponse]
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	return env.Result, nil
}

func (c *APIClient) GetFullUserInfo(userID string) (*UserInfoResponse, error) {
	b, status, err := c.do("GET", "/api/account/userInfo/"+userID, nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, apiError(status, b)
	}
	var env Envelope[UserInfoResponse]
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	return env.Result, nil
}

func (c *APIClient) UpdateUserInfo(firstName, lastName, dob string) (*UserInfoResponse, error) {
	payload := map[string]interface{}{
		"firstName":   firstName,
		"lastName":    lastName,
		"dateOfBirth": dob,
	}
	b, status, err := c.do("PUT", "/api/account/userInfo", payload)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, apiError(status, b)
	}
	var env Envelope[UserInfoResponse]
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	return env.Result, nil
}

func (c *APIClient) ListPATs() ([]TokenDtoResponse, error) {
	b, status, err := c.do("GET", "/api/account/personalAccessToken", nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, apiError(status, b)
	}
	var env EnvelopeList[TokenDtoResponse]
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	return env.Result, nil
}

func (c *APIClient) CreatePAT(description string, expiration time.Time, scopes []string) (string, error) {
	payload := map[string]interface{}{
		"description": description,
		"expiration":  expiration.Format(time.RFC3339),
		"scopes":      scopes,
	}
	b, status, err := c.do("POST", "/api/account/personalAccessToken", payload)
	if err != nil {
		return "", err
	}
	if status != 201 {
		return "", apiError(status, b)
	}
	var env struct {
		Result *struct {
			Token string `json:"token"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		return "", err
	}
	if env.Result == nil {
		return "", fmt.Errorf("no result in response")
	}
	return env.Result.Token, nil
}

func (c *APIClient) RevokePAT(key string) error {
	_, status, err := c.do("DELETE", "/api/account/personalAccessToken/"+key, nil)
	if err != nil {
		return err
	}
	if status != 204 {
		return fmt.Errorf("revoke failed with status %d", status)
	}
	return nil
}

func (c *APIClient) ListPhones() ([]PhoneNumberResponse, error) {
	b, status, err := c.do("GET", "/api/account/PhoneNumber", nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, apiError(status, b)
	}
	var env EnvelopeList[PhoneNumberResponse]
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	return env.Result, nil
}

func (c *APIClient) CreatePhone(number, label, countryCode string, allowSMS, allowVoice, isDefault bool) (*PhoneNumberResponse, error) {
	payload := map[string]interface{}{
		"number":          number,
		"label":           label,
		"countryCode":     countryCode,
		"allowSms":        allowSMS,
		"allowVoice":      allowVoice,
		"isDefaultNumber": isDefault,
	}
	b, status, err := c.do("POST", "/api/account/PhoneNumber", payload)
	if err != nil {
		return nil, err
	}
	if status != 201 {
		return nil, apiError(status, b)
	}
	var env Envelope[PhoneNumberResponse]
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	return env.Result, nil
}

func (c *APIClient) DeletePhone(id string) error {
	_, status, err := c.do("DELETE", "/api/account/PhoneNumber/"+id, nil)
	if err != nil {
		return err
	}
	if status != 204 {
		return fmt.Errorf("delete failed with status %d", status)
	}
	return nil
}

func (c *APIClient) ListAddresses() ([]AddressResponse, error) {
	b, status, err := c.do("GET", "/api/account/PhysicalAddress", nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, apiError(status, b)
	}
	var env EnvelopeList[AddressResponse]
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	return env.Result, nil
}

func (c *APIClient) CreateAddress(label, address1, address2, city, state, zip, country, countryLabel string, isShipping bool) (*AddressResponse, error) {
	payload := map[string]interface{}{
		"label":             label,
		"address1":          address1,
		"address2":          address2,
		"city":              city,
		"governingDistrict": state,
		"postalArea":        zip,
		"country":           country,
		"countryLabel":      countryLabel,
		"isShippingAddress": isShipping,
	}
	b, status, err := c.do("POST", "/api/account/PhysicalAddress", payload)
	if err != nil {
		return nil, err
	}
	if status != 201 {
		return nil, apiError(status, b)
	}
	var env Envelope[AddressResponse]
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	return env.Result, nil
}

func (c *APIClient) DeleteAddress(id string) error {
	_, status, err := c.do("DELETE", "/api/account/PhysicalAddress/"+id, nil)
	if err != nil {
		return err
	}
	if status != 204 {
		return fmt.Errorf("delete failed with status %d", status)
	}
	return nil
}

func (c *APIClient) ListAgreements() ([]AgreementResponse, error) {
	b, status, err := c.do("GET", "/api/account/agreement", nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, apiError(status, b)
	}
	var env EnvelopeList[AgreementResponse]
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	return env.Result, nil
}

func (c *APIClient) GetUserHistory() ([]UserHistoryResponse, error) {
	b, status, err := c.do("GET", "/api/account/history", nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, apiError(status, b)
	}
	var env EnvelopeList[UserHistoryResponse]
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	return env.Result, nil
}

func (c *APIClient) GetPATs() ([]TokenDtoResponse, error) {
	return c.ListPATs()
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func apiError(status int, body []byte) error {
	var prob struct {
		Title  string              `json:"title"`
		Detail string              `json:"detail"`
		Errors map[string][]string `json:"errors"`
	}
	if err := json.Unmarshal(body, &prob); err == nil {
		if len(prob.Errors) > 0 {
			var parts []string
			for field, msgs := range prob.Errors {
				parts = append(parts, field+": "+strings.Join(msgs, "; "))
			}
			return fmt.Errorf("API %d: %s", status, strings.Join(parts, " | "))
		}
		if prob.Title != "" || prob.Detail != "" {
			return fmt.Errorf("API %d: %s %s", status, prob.Title, prob.Detail)
		}
	}
	return fmt.Errorf("API %d: %s", status, string(body))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func formatDate(s string) string {
	if s == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t, err = time.Parse("2006-01-02T15:04:05", s)
		if err != nil {
			return s
		}
	}
	return t.Format("2006-01-02 15:04")
}
