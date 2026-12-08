package monitor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Notifier interface {
	Send(ctx context.Context, title, content string) error
}

type NotifyClient struct {
	client *http.Client
	url    string
	appID  string
	token  string
}

func NewNotifyClient(client *http.Client, baseURL, appID, token string) *NotifyClient {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &NotifyClient{
		client: client,
		url:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		appID:  strings.TrimSpace(appID),
		token:  strings.TrimSpace(token),
	}
}

func (c *NotifyClient) Configured() bool {
	return c != nil && c.url != "" && c.appID != "" && c.token != ""
}

func (c *NotifyClient) Send(ctx context.Context, title, content string) error {
	if !c.Configured() {
		return fmt.Errorf("notify 通道未配置")
	}
	payload, err := json.Marshal(map[string]string{
		"title":   strings.TrimSpace(title),
		"content": strings.TrimSpace(content),
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+"/api/v1/notify/"+c.appID, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("调用 notify 失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("notify 返回 HTTP %d", resp.StatusCode)
	}
	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("解析 notify 响应失败: %w", err)
	}
	if result.Code != 0 {
		return fmt.Errorf("notify 发送失败: %s", result.Msg)
	}
	return nil
}
