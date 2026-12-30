package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// UpsertMRNote rewrites the newest merge request note starting with marker, or
// creates one. It needs a token with the api scope.
func (c *Client) UpsertMRNote(ctx context.Context, project string, iid int, marker, body string) (updated bool, err error) {
	notes := fmt.Sprintf("/projects/%s/merge_requests/%d/notes", url.PathEscape(project), iid)
	id, err := c.findMRNote(ctx, notes, marker)
	if err != nil {
		return false, err
	}
	if id != 0 {
		err = c.sendNote(ctx, http.MethodPut, fmt.Sprintf("%s/%d", notes, id), body)
		if err == nil {
			return true, nil
		}
		// A note left by another user (e.g. a rotated token) may not be editable.
		var ae *APIError
		if !errors.As(err, &ae) || (ae.Status != http.StatusForbidden && ae.Status != http.StatusNotFound) {
			return false, err
		}
	}
	return false, c.sendNote(ctx, http.MethodPost, notes, body)
}

func (c *Client) findMRNote(ctx context.Context, notes, marker string) (int64, error) {
	for page := 1; page > 0; {
		q := url.Values{}
		q.Set("sort", "desc")
		q.Set("order_by", "created_at")
		q.Set("per_page", strconv.Itoa(c.PerPage))
		q.Set("page", strconv.Itoa(page))
		body, hdr, err := c.do(ctx, http.MethodGet, notes, q)
		if err != nil {
			return 0, err
		}
		var batch []struct {
			ID     int64  `json:"id"`
			Body   string `json:"body"`
			System bool   `json:"system"`
		}
		if err := json.Unmarshal(body, &batch); err != nil {
			return 0, err
		}
		for _, n := range batch {
			if !n.System && strings.HasPrefix(n.Body, marker) {
				return n.ID, nil
			}
		}
		page, _ = strconv.Atoi(hdr.Get("X-Next-Page"))
	}
	return 0, nil
}

// sendNote writes a note once: retrying a POST could duplicate the comment.
func (c *Client) sendNote(ctx context.Context, method, path, body string) error {
	payload, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.apiURL(path, nil), strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	if c.Token != "" {
		req.Header.Set("PRIVATE-TOKEN", c.Token)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return &APIError{Status: resp.StatusCode, Body: string(msg), Path: path}
	}
	return nil
}
