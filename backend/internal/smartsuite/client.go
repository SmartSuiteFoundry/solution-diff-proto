package smartsuite

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const defaultBaseURL = "https://app.smartsuite.com/api/v1"

type Client struct {
    BaseURL string
    Token   string
    HTTP    *http.Client
}

type CheckAuthResponse struct {
	Authenticated bool `json:"authenticated"`
	User          struct {
		AccountMembers []struct {
			AccountSlug   string `json:"account_slug"`
			AccountName   string `json:"account_name"`
			Name          string `json:"name"`
			WorkspaceName string `json:"workspace_name"`
		} `json:"account_members"`
	} `json:"user"`
}

type Account struct {
	ID   int64  `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type Solution struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Display    string         `json:"display"`
	Properties map[string]any `json:"properties,omitempty"`
}

type Field struct {
	Slug       string         `json:"slug"`
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	Properties map[string]any `json:"properties,omitempty"`
}

type Table struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Display    string         `json:"display"`
	Fields     []Field        `json:"fields"`
	Properties map[string]any `json:"properties,omitempty"`
}

type SolutionBundle struct {
	SolutionID   string         `json:"solution_id"`
	SolutionName string         `json:"solution_name"`
	Tables       []Table        `json:"tables"`
	Properties   map[string]any `json:"properties,omitempty"`
}

func NewClient(baseURL, token string) *Client {
    resolved := strings.TrimSpace(baseURL)
    if resolved == "" {
        resolved = defaultBaseURL
    }

    return &Client{
        BaseURL: strings.TrimRight(resolved, "/"),
        Token:   token,
        HTTP: &http.Client{
            Timeout: 20 * time.Second,
        },
    }
}

func (c *Client) CheckAuth(ctx context.Context) (CheckAuthResponse, error) {
    var out CheckAuthResponse
    if strings.TrimSpace(c.Token) == "" {
        return out, fmt.Errorf("token is required")
    }

    req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/users/check_auth/", bytes.NewReader(nil))
    if err != nil {
        return out, err
    }

    req.Header.Set("Authorization", "Token "+c.Token)
    req.Header.Set("Content-Type", "application/json")

    resp, err := c.HTTP.Do(req)
    if err != nil {
        return out, err
    }
    defer resp.Body.Close()

    if resp.StatusCode >= 400 {
        body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
        return out, fmt.Errorf("check_auth failed: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
    }

    if err = json.NewDecoder(resp.Body).Decode(&out); err != nil {
        return out, err
    }

	return out, nil
}

func (c *Client) ListAccounts(ctx context.Context) ([]Account, error) {
	if strings.TrimSpace(c.Token) == "" {
		return nil, fmt.Errorf("token is required")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/accounts/", bytes.NewReader(nil))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Token "+c.Token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("accounts failed: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var accounts []Account
	if err = json.NewDecoder(resp.Body).Decode(&accounts); err != nil {
		return nil, err
	}

	return accounts, nil
}

func (c *Client) ListSolutions(ctx context.Context, accountID int64, workspaceSlug string) ([]Solution, error) {
	if strings.TrimSpace(c.Token) == "" {
		return nil, fmt.Errorf("token is required")
	}
	workspaceSlug = strings.TrimSpace(workspaceSlug)
	if workspaceSlug == "" && accountID <= 0 {
		return nil, fmt.Errorf("workspace or account id is required")
	}

	accountIDRaw := ""
	if accountID > 0 {
		accountIDRaw = strconv.FormatInt(accountID, 10)
	}

	candidates := []struct {
		path       string
		queryKey   string
		queryValue string
	}{
		{path: "/solutions/", queryKey: "account", queryValue: accountIDRaw},
		{path: "/solutions/", queryKey: "account_id", queryValue: accountIDRaw},
		{path: "/solutions/", queryKey: "account_slug", queryValue: workspaceSlug},
		{path: "/applications/", queryKey: "account", queryValue: accountIDRaw},
		{path: "/applications/", queryKey: "account_id", queryValue: accountIDRaw},
		{path: "/applications/", queryKey: "account_slug", queryValue: workspaceSlug},
	}

	var lastErr error
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate.queryValue) == "" {
			continue
		}
		solutions, err := c.fetchSolutionsWithCandidate(ctx, candidate.path, candidate.queryKey, candidate.queryValue, accountID)
		if err == nil {
			return solutions, nil
		}
		lastErr = err
	}

	return nil, fmt.Errorf("could not retrieve solutions: %w", lastErr)
}

func (c *Client) fetchSolutionsWithCandidate(ctx context.Context, path, queryKey, queryValue string, accountID int64) ([]Solution, error) {
	values := url.Values{}
	values.Set(queryKey, queryValue)

	reqURL := c.BaseURL + path + "?" + values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, bytes.NewReader(nil))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Token "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	if accountID > 0 {
		req.Header.Set("account-id", strconv.FormatInt(accountID, 10))
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("solutions fetch failed (%s): status %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	solutions, err := decodeSolutions(body)
	if err != nil {
		return nil, err
	}

	return solutions, nil
}

func decodeSolutions(body []byte) ([]Solution, error) {
	var payload any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}

	items := extractObjectArray(payload)
	result := make([]Solution, 0, len(items))
	seen := make(map[string]struct{})

	for _, item := range items {
		id := firstNonEmptyString(item, "id", "_id", "solution_id")
		name := firstNonEmptyString(item, "name", "title", "label", "solution_name")
		if id == "" {
			continue
		}
		if name == "" {
			name = id
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}

		display := id
		if !strings.EqualFold(strings.TrimSpace(name), id) {
			display = fmt.Sprintf("%s (%s)", name, id)
		}

		result = append(result, Solution{
			ID:         id,
			Name:       name,
			Display:    display,
			Properties: sanitizeProperties(item, "id", "_id", "solution_id", "name", "title", "label", "solution_name"),
		})
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].Display < result[j].Display
	})

	return result, nil
}

func extractObjectArray(payload any) []map[string]any {
	switch typed := payload.(type) {
	case []any:
		return objectsFromArray(typed)
	case map[string]any:
		for _, key := range []string{"results", "data", "applications", "solutions", "items"} {
			if raw, ok := typed[key]; ok {
				if arr, ok := raw.([]any); ok {
					return objectsFromArray(arr)
				}
			}
		}
		// Fallback: if map itself looks like solution object, return single item.
		return []map[string]any{typed}
	default:
		return []map[string]any{}
	}
}

func objectsFromArray(values []any) []map[string]any {
	out := make([]map[string]any, 0, len(values))
	for _, value := range values {
		if object, ok := value.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}

func firstNonEmptyString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		raw, ok := values[key]
		if !ok {
			continue
		}
		switch typed := raw.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				return strings.TrimSpace(typed)
			}
		case float64:
			return strings.TrimSpace(fmt.Sprintf("%.0f", typed))
		}
	}
	return ""
}

func (c *Client) GetSolutionBundle(ctx context.Context, accountID int64, solutionID string) (SolutionBundle, error) {
	solutionID = strings.TrimSpace(solutionID)
	if solutionID == "" {
		return SolutionBundle{}, fmt.Errorf("solution id is required")
	}
	if accountID <= 0 {
		return SolutionBundle{}, fmt.Errorf("account id is required")
	}

	accountIDRaw := strconv.FormatInt(accountID, 10)
	candidates := []string{
		fmt.Sprintf("/applications/%s/", solutionID),
		fmt.Sprintf("/solutions/%s/", solutionID),
	}

	var lastErr error
	for _, path := range candidates {
		bundle, err := c.fetchSolutionBundleCandidate(ctx, path, accountIDRaw, solutionID)
		if err == nil {
			if bundleNeedsTableListFallback(bundle, solutionID) {
				if tables, tableErr := c.listTablesForSolution(ctx, accountID, solutionID); tableErr == nil {
					bundle.Tables = tables
				}
			}
			bundle.Tables = c.hydrateMissingTableFields(ctx, accountID, bundle.Tables)
			return bundle, nil
		}
		lastErr = err
	}

	// Fallback path: some tenants do not expose solution detail by slug, but
	// still allow listing tables by solution/application reference.
	tables, tableErr := c.listTablesForSolution(ctx, accountID, solutionID)
	if tableErr == nil {
		tables = c.hydrateMissingTableFields(ctx, accountID, tables)
		return SolutionBundle{
			SolutionID:   solutionID,
			SolutionName: solutionID,
			Tables:       tables,
		}, nil
	}

	if lastErr != nil && tableErr != nil {
		return SolutionBundle{}, fmt.Errorf("could not retrieve solution bundle: detail_error=%v; table_error=%v", lastErr, tableErr)
	}
	if lastErr != nil {
		return SolutionBundle{}, fmt.Errorf("could not retrieve solution bundle: %w", lastErr)
	}
	if tableErr != nil {
		return SolutionBundle{}, fmt.Errorf("could not retrieve solution bundle: %w", tableErr)
	}
	return SolutionBundle{}, fmt.Errorf("could not retrieve solution bundle")
}

func bundleNeedsTableListFallback(bundle SolutionBundle, solutionID string) bool {
	if len(bundle.Tables) == 0 {
		return true
	}
	hasFieldData := false
	for _, table := range bundle.Tables {
		if len(table.Fields) > 0 {
			hasFieldData = true
			break
		}
	}
	if hasFieldData {
		return false
	}
	// Guard against accidentally parsing a solution payload as a single table.
	if len(bundle.Tables) == 1 &&
		strings.EqualFold(strings.TrimSpace(bundle.Tables[0].ID), strings.TrimSpace(solutionID)) {
		return true
	}
	return true
}

func (c *Client) listTablesForSolution(ctx context.Context, accountID int64, solutionID string) ([]Table, error) {
	accountIDRaw := strconv.FormatInt(accountID, 10)
	candidates := []struct {
		path       string
		queryKey   string
		queryValue string
	}{
		{path: "/tables/", queryKey: "solution", queryValue: solutionID},
		{path: "/tables/", queryKey: "application", queryValue: solutionID},
		{path: "/applications/", queryKey: "solution", queryValue: solutionID},
		{path: fmt.Sprintf("/applications/%s/tables/", solutionID), queryKey: "", queryValue: ""},
		{path: fmt.Sprintf("/solutions/%s/tables/", solutionID), queryKey: "", queryValue: ""},
	}

	var lastErr error
	for _, candidate := range candidates {
		tables, err := c.fetchTablesCandidate(ctx, accountIDRaw, candidate.path, candidate.queryKey, candidate.queryValue)
		if err == nil && len(tables) > 0 {
			return tables, nil
		}
		if err != nil {
			lastErr = err
		}
	}

	if lastErr != nil {
		return nil, lastErr
	}
	return []Table{}, nil
}

func (c *Client) fetchTablesCandidate(ctx context.Context, accountIDRaw, path, queryKey, queryValue string) ([]Table, error) {
	reqURL := c.BaseURL + path
	if queryKey != "" {
		values := url.Values{}
		values.Set(queryKey, queryValue)
		reqURL += "?" + values.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, bytes.NewReader(nil))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Token "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("account-id", accountIDRaw)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("table list fetch failed (%s): status %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var payload any
	if err = json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}

	return extractTables(payload), nil
}

func (c *Client) hydrateMissingTableFields(ctx context.Context, accountID int64, tables []Table) []Table {
	if len(tables) == 0 {
		return tables
	}
	accountIDRaw := strconv.FormatInt(accountID, 10)
	out := make([]Table, 0, len(tables))
	for _, table := range tables {
		if len(table.Fields) > 0 || strings.TrimSpace(table.ID) == "" {
			out = append(out, table)
			continue
		}
		hydrated, err := c.fetchTableDetails(ctx, accountIDRaw, table.ID)
		if err == nil && len(hydrated.Fields) > 0 {
			if strings.TrimSpace(hydrated.Name) != "" {
				table.Name = hydrated.Name
				table.Display = hydrated.Display
			}
			table.Fields = hydrated.Fields
		}
		out = append(out, table)
	}
	return out
}

func (c *Client) fetchTableDetails(ctx context.Context, accountIDRaw, tableID string) (Table, error) {
	candidates := []string{
		fmt.Sprintf("/tables/%s/", tableID),
		fmt.Sprintf("/table/%s/", tableID),
	}
	var lastErr error
	for _, path := range candidates {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, bytes.NewReader(nil))
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Authorization", "Token "+c.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("account-id", accountIDRaw)

		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			continue
		}

		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode >= 400 {
			lastErr = fmt.Errorf("table detail fetch failed (%s): status %d", path, resp.StatusCode)
			continue
		}

		var payload any
		if err = json.Unmarshal(body, &payload); err != nil {
			lastErr = err
			continue
		}
		root := firstObject(payload)
		table := parseTable(root)
		if table.ID == "" {
			table.ID = tableID
		}
		return table, nil
	}
	return Table{}, lastErr
}

func (c *Client) fetchSolutionBundleCandidate(ctx context.Context, path, accountIDRaw, solutionID string) (SolutionBundle, error) {
	reqURL := c.BaseURL + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, bytes.NewReader(nil))
	if err != nil {
		return SolutionBundle{}, err
	}

	req.Header.Set("Authorization", "Token "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("account-id", accountIDRaw)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return SolutionBundle{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return SolutionBundle{}, fmt.Errorf("solution bundle fetch failed (%s): status %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return SolutionBundle{}, err
	}

	var payload any
	if err = json.Unmarshal(body, &payload); err != nil {
		return SolutionBundle{}, err
	}

	root := firstObject(payload)
	name := firstNonEmptyString(root, "name", "title", "label", "solution_name")
	if name == "" {
		name = solutionID
	}

	tables := extractTables(payload)
	return SolutionBundle{
		SolutionID:   solutionID,
		SolutionName: name,
		Tables:       tables,
		Properties: sanitizeProperties(
			root,
			"id",
			"_id",
			"solution_id",
			"name",
			"title",
			"label",
			"solution_name",
			"tables",
			"table_list",
			"fields",
			"columns",
			"field_list",
			"structure",
		),
	}, nil
}

func firstObject(payload any) map[string]any {
	switch typed := payload.(type) {
	case map[string]any:
		return typed
	case []any:
		for _, item := range typed {
			if obj, ok := item.(map[string]any); ok {
				return obj
			}
		}
	}
	return map[string]any{}
}

func extractTables(payload any) []Table {
	candidates := make([][]any, 0)
	switch typed := payload.(type) {
	case []any:
		// /tables/ commonly returns a root array of table objects.
		candidates = append(candidates, typed)
	case map[string]any:
		// If the root itself looks like a table object, include it.
		if looksLikeTableObject(typed) {
			candidates = append(candidates, []any{typed})
		}
	}
	collectNamedArrays(payload, "tables", &candidates)
	collectNamedArrays(payload, "table_list", &candidates)

	seen := make(map[string]struct{})
	out := make([]Table, 0)
	for _, arr := range candidates {
		for _, raw := range arr {
			obj, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			table := parseTable(obj)
			if table.ID == "" && table.Name == "" {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(table.ID))
			if key == "" {
				key = strings.ToLower(strings.TrimSpace(table.Name))
			}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, table)
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Display < out[j].Display
	})
	return out
}

func looksLikeTableObject(values map[string]any) bool {
	if values == nil {
		return false
	}
	if strings.TrimSpace(firstNonEmptyString(values, "id", "_id", "table_id")) == "" {
		return false
	}
	// Table payloads consistently include one or more of these keys.
	for _, key := range []string{
		"solution",
		"solution_id",
		"record_term",
		"fields_count",
		"primary_field",
		"structure_layout",
		"field_permissions",
		"fields",
		"columns",
		"field_list",
	} {
		if _, ok := values[key]; ok {
			return true
		}
	}
	if raw, ok := values["structure"]; ok {
		if structure, ok := raw.([]any); ok && len(structure) > 0 {
			for _, item := range structure {
				obj, ok := item.(map[string]any)
				if !ok {
					continue
				}
				if strings.TrimSpace(firstNonEmptyString(obj, "slug", "field_slug")) != "" ||
					strings.TrimSpace(firstNonEmptyString(obj, "field_type", "type", "fieldType")) != "" {
					return true
				}
			}
		}
	}
	return false
}

func collectNamedArrays(payload any, key string, out *[][]any) {
	switch typed := payload.(type) {
	case map[string]any:
		for k, v := range typed {
			if strings.EqualFold(strings.TrimSpace(k), key) {
				if arr, ok := v.([]any); ok {
					*out = append(*out, arr)
				}
			}
			collectNamedArrays(v, key, out)
		}
	case []any:
		for _, item := range typed {
			collectNamedArrays(item, key, out)
		}
	}
}

func parseTable(values map[string]any) Table {
	id := firstNonEmptyString(values, "id", "_id", "table_id")
	name := firstNonEmptyString(values, "name", "title", "label", "table_name")
	if id == "" {
		return Table{}
	}
	if name == "" {
		name = id
	}
	display := id
	if id != "" && name != "" && !strings.EqualFold(strings.TrimSpace(id), strings.TrimSpace(name)) {
		display = fmt.Sprintf("%s (%s)", name, id)
	}

	fields := parseFields(values)
	return Table{
		ID:      id,
		Name:    name,
		Display: display,
		Fields:  fields,
		Properties: sanitizeProperties(
			values,
			"id",
			"_id",
			"table_id",
			"name",
			"title",
			"label",
			"table_name",
			"fields",
			"columns",
			"field_list",
			"structure",
		),
	}
}

func parseFields(values map[string]any) []Field {
	arrays := make([][]any, 0)
	for _, key := range []string{"fields", "columns", "field_list", "structure"} {
		if raw, ok := values[key]; ok {
			if arr, ok := raw.([]any); ok {
				arrays = append(arrays, arr)
			}
		}
	}

	seen := make(map[string]struct{})
	out := make([]Field, 0)
	for _, arr := range arrays {
		for _, raw := range arr {
			obj, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			field := Field{
				Slug: firstNonEmptyString(obj, "slug", "field_slug", "key", "id"),
				Name: firstNonEmptyString(obj, "label", "name", "title", "display_name"),
				Type: firstNonEmptyString(obj, "field_type", "type", "fieldType"),
				Properties: sanitizeProperties(
					obj,
					"slug",
					"field_slug",
					"key",
					"id",
					"label",
					"name",
					"title",
					"display_name",
					"field_type",
					"type",
					"fieldType",
				),
			}
			if field.Slug == "" && field.Name == "" {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(field.Slug))
			if key == "" {
				key = strings.ToLower(strings.TrimSpace(field.Name))
			}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, field)
		}
	}

	sort.Slice(out, func(i, j int) bool {
		left := strings.ToLower(strings.TrimSpace(out[i].Slug + out[i].Name))
		right := strings.ToLower(strings.TrimSpace(out[j].Slug + out[j].Name))
		return left < right
	})
	return out
}

func sanitizeProperties(values map[string]any, excludedKeys ...string) map[string]any {
	if len(values) == 0 {
		return map[string]any{}
	}

	excluded := make(map[string]struct{}, len(excludedKeys))
	for _, key := range excludedKeys {
		excluded[strings.ToLower(strings.TrimSpace(key))] = struct{}{}
	}

	out := make(map[string]any)
	for key, value := range values {
		normalized := strings.ToLower(strings.TrimSpace(key))
		if _, skip := excluded[normalized]; skip {
			continue
		}
		out[key] = value
	}
	return out
}
