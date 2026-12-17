package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type client struct {
	base  string
	token string
}
type manga struct {
	ID          string
	Title       string
	Author      string
	Genres      []string
	Status      string
	Description string
	Total       int `json:"total_chapters"`
}
type entry struct {
	ID      string `json:"manga_id"`
	Chapter int    `json:"current_chapter"`
	Status  string
	Version int
}

var transport = &http.Client{Timeout: 5 * time.Second}

func (api client) request(method, path string, body, result any) error {
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequest(method, api.base+path, &payload)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if api.token != "" {
		req.Header.Set("Authorization", "Bearer "+api.token)
	}
	resp, err := transport.Do(req)
	if err != nil {
		return fmt.Errorf("Backend offline. Check the server and retry.")
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var msg struct{ Error string }
		if json.NewDecoder(resp.Body).Decode(&msg) != nil || msg.Error == "" {
			msg.Error = resp.Status
		}
		return fmt.Errorf("%d: %s", resp.StatusCode, msg.Error)
	}
	if result != nil {
		return json.NewDecoder(resp.Body).Decode(result)
	}
	return nil
}
