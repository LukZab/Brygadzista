// Package tg to cienki klient Telegram Bot API (long-polling, wiadomości, przyciski, pliki).
package tg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"
)

type User struct {
	ID                      int64  `json:"id"`
	IsBot                   bool   `json:"is_bot"`
	FirstName               string `json:"first_name"`
	LastName                string `json:"last_name"`
	Username                string `json:"username"`
	CanReadAllGroupMessages bool   `json:"can_read_all_group_messages"`
}

// FullName — imię i nazwisko (zapasowo @username).
func (u User) FullName() string {
	n := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if n == "" && u.Username != "" {
		n = "@" + u.Username
	}
	return n
}

type Chat struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
	Photo *struct {
		SmallFileID string `json:"small_file_id"`
	} `json:"photo"`
}

type Message struct {
	MessageID int64  `json:"message_id"`
	From      *User  `json:"from"`
	Chat      Chat   `json:"chat"`
	Date      int64  `json:"date"`
	Text      string `json:"text"`
	Location  *struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	} `json:"location"`
	NewChatMembers  []User `json:"new_chat_members"`
	MigrateToChatID int64  `json:"migrate_to_chat_id"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

type ChatMemberUpdated struct {
	Chat          Chat `json:"chat"`
	From          User `json:"from"`
	NewChatMember struct {
		Status string `json:"status"`
	} `json:"new_chat_member"`
}

type Update struct {
	UpdateID      int64              `json:"update_id"`
	Message       *Message           `json:"message"`
	CallbackQuery *CallbackQuery     `json:"callback_query"`
	MyChatMember  *ChatMemberUpdated `json:"my_chat_member"`
}

// Button — przycisk inline: Text + callback Data albo adres URL (przycisk otwiera link).
type Button struct{ Text, Data, URL string }

// Inline — klawiatura inline (wiersze przycisków).
type Inline [][]Button

// ReplyKB — stała klawiatura pod polem wpisywania.
type ReplyKB [][]string

type Command struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

// CommandScope — zakres widoczności listy komend (BotCommandScope). nil = zakres domyślny.
type CommandScope struct {
	Type   string `json:"type"` // default | all_private_chats | all_group_chats | chat | chat_member
	ChatID int64  `json:"chat_id,omitempty"`
	UserID int64  `json:"user_id,omitempty"`
}

// API — to, czego potrzebuje bot (ułatwia testy z atrapą).
type API interface {
	Send(chat int64, text string, markup any) (int64, error)
	Edit(chat, msg int64, text string, markup any) error
	AnswerCallback(id, text string) error
	DeleteMessage(chat, msg int64) error
	SendDocument(chat int64, name, mime string, data []byte, caption string) error
	GetUpdates(offset int64, timeoutSec int) ([]Update, error)
	GetMe() (User, error)
	GetChatAdministrators(chat int64) ([]User, error)
	SetMyCommands(cmds []Command, scope *CommandScope) error
	GetChat(chat int64) (Chat, error)
	GetChatMember(chat, user int64) (User, error)
	CanDeleteMessages(chat, user int64) (bool, error)
}

// Client — prawdziwy klient HTTP.
type Client struct {
	token string
	http  *http.Client
	base  string
}

func NewClient(token string) *Client {
	return &Client{token: token, http: &http.Client{Timeout: 60 * time.Second}, base: "https://api.telegram.org"}
}

func markupValue(m any) any {
	switch v := m.(type) {
	case nil:
		return nil
	case Inline:
		rows := make([][]map[string]string, len(v))
		for i, r := range v {
			for _, b := range r {
				if b.URL != "" {
					rows[i] = append(rows[i], map[string]string{"text": b.Text, "url": b.URL})
					continue
				}
				rows[i] = append(rows[i], map[string]string{"text": b.Text, "callback_data": b.Data})
			}
		}
		return map[string]any{"inline_keyboard": rows}
	case ReplyKB:
		rows := make([][]map[string]string, len(v))
		for i, r := range v {
			for _, t := range r {
				rows[i] = append(rows[i], map[string]string{"text": t})
			}
		}
		return map[string]any{"keyboard": rows, "resize_keyboard": true, "is_persistent": true}
	}
	return m
}

type apiResp struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	Description string          `json:"description"`
}

func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	body, _ := json.Marshal(params)
	req, err := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("%s/bot%s/%s", c.base, c.token, method), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return c.clean(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var ar apiResp
	if err := json.Unmarshal(raw, &ar); err != nil {
		return fmt.Errorf("telegram %s: %v", method, err)
	}
	if !ar.OK {
		return fmt.Errorf("telegram %s: %s", method, ar.Description)
	}
	if out != nil {
		return json.Unmarshal(ar.Result, out)
	}
	return nil
}

func (c *Client) Send(chat int64, text string, markup any) (int64, error) {
	p := map[string]any{"chat_id": chat, "text": text}
	if mv := markupValue(markup); mv != nil {
		p["reply_markup"] = mv
	}
	var m Message
	if err := c.call(context.Background(), "sendMessage", p, &m); err != nil {
		return 0, err
	}
	return m.MessageID, nil
}

func (c *Client) Edit(chat, msg int64, text string, markup any) error {
	p := map[string]any{"chat_id": chat, "message_id": msg, "text": text}
	if mv := markupValue(markup); mv != nil {
		p["reply_markup"] = mv
	}
	return c.call(context.Background(), "editMessageText", p, nil)
}

// DeleteMessage kasuje wiadomość (w grupie bot musi mieć prawo usuwania; w czacie prywatnym — do 48 godzin).
func (c *Client) DeleteMessage(chat, msg int64) error {
	return c.call(context.Background(), "deleteMessage", map[string]any{"chat_id": chat, "message_id": msg}, nil)
}

func (c *Client) AnswerCallback(id, text string) error {
	p := map[string]any{"callback_query_id": id}
	if text != "" {
		p["text"] = text
	}
	return c.call(context.Background(), "answerCallbackQuery", p, nil)
}

func (c *Client) GetUpdates(offset int64, timeoutSec int) ([]Update, error) {
	p := map[string]any{"timeout": timeoutSec, "allowed_updates": []string{"message", "callback_query", "my_chat_member"}}
	if offset == -1 {
		p["offset"] = -1
		p["limit"] = 1
	} else {
		p["offset"] = offset
		p["limit"] = 20
	}
	var ups []Update
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSec+15)*time.Second)
	defer cancel()
	err := c.call(ctx, "getUpdates", p, &ups)
	return ups, err
}

func (c *Client) GetMe() (User, error) {
	var u User
	err := c.call(context.Background(), "getMe", map[string]any{}, &u)
	return u, err
}

func (c *Client) GetChatAdministrators(chat int64) ([]User, error) {
	var res []struct {
		User User `json:"user"`
	}
	if err := c.call(context.Background(), "getChatAdministrators", map[string]any{"chat_id": chat}, &res); err != nil {
		return nil, err
	}
	out := make([]User, 0, len(res))
	for _, r := range res {
		out = append(out, r.User)
	}
	return out, nil
}

func (c *Client) SetMyCommands(cmds []Command, scope *CommandScope) error {
	params := map[string]any{"commands": cmds}
	if scope != nil {
		params["scope"] = scope
	}
	if err := c.call(context.Background(), "setMyCommands", params, nil); err != nil {
		return err
	}
	if scope != nil {
		return nil
	}
	return c.call(context.Background(), "setChatMenuButton", map[string]any{"menu_button": map[string]string{"type": "commands"}}, nil)
}

func (c *Client) SendDocument(chat int64, name, mime string, data []byte, caption string) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("chat_id", fmt.Sprint(chat))
	if caption != "" {
		_ = w.WriteField("caption", caption)
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="document"; filename="%s"`, name))
	h.Set("Content-Type", mime)
	part, _ := w.CreatePart(h)
	_, _ = part.Write(data)
	_ = w.Close()
	req, _ := http.NewRequest("POST", fmt.Sprintf("%s/bot%s/sendDocument", c.base, c.token), &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.http.Do(req)
	if err != nil {
		return c.clean(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var ar apiResp
	if json.Unmarshal(raw, &ar) != nil || !ar.OK {
		return fmt.Errorf("telegram sendDocument: %s", ar.Description)
	}
	return nil
}

func (c *Client) GetChat(chat int64) (Chat, error) {
	var ch Chat
	err := c.call(context.Background(), "getChat", map[string]any{"chat_id": chat}, &ch)
	return ch, err
}

func (c *Client) GetChatMember(chat, user int64) (User, error) {
	var res struct {
		User User `json:"user"`
	}
	err := c.call(context.Background(), "getChatMember", map[string]any{"chat_id": chat, "user_id": user}, &res)
	return res.User, err
}

// CanDeleteMessages — czy użytkownik (bot) ma w czacie prawo usuwania wiadomości (właściciel albo administrator z tym prawem).
func (c *Client) CanDeleteMessages(chat, user int64) (bool, error) {
	var res struct {
		Status            string `json:"status"`
		CanDeleteMessages bool   `json:"can_delete_messages"`
	}
	if err := c.call(context.Background(), "getChatMember", map[string]any{"chat_id": chat, "user_id": user}, &res); err != nil {
		return false, err
	}
	return res.Status == "creator" || (res.Status == "administrator" && res.CanDeleteMessages), nil
}

// Photos — pobieranie zdjęć profilowych (osoby, bot, grupy).
type Photos interface {
	UserPhotoFileID(user int64) (string, error)
	ChatPhotoFileID(chat int64) (string, error)
	Download(fileID string) ([]byte, error)
}

// UserPhotoFileID zwraca file_id małego zdjęcia profilowego ("" gdy brak).
func (c *Client) UserPhotoFileID(user int64) (string, error) {
	var res struct {
		Photos [][]struct {
			FileID string `json:"file_id"`
			Width  int    `json:"width"`
		} `json:"photos"`
	}
	if err := c.call(context.Background(), "getUserProfilePhotos", map[string]any{"user_id": user, "limit": 1}, &res); err != nil {
		return "", err
	}
	if len(res.Photos) == 0 || len(res.Photos[0]) == 0 {
		return "", nil
	}
	best := res.Photos[0][0]
	for _, p := range res.Photos[0] { // najmniejsze zdjęcie o szerokości >= 160 (inaczej największe z dostępnych)
		if p.Width >= 160 && (best.Width < 160 || p.Width < best.Width) {
			best = p
		}
	}
	return best.FileID, nil
}

func (c *Client) ChatPhotoFileID(chat int64) (string, error) {
	ch, err := c.GetChat(chat)
	if err != nil || ch.Photo == nil {
		return "", err
	}
	return ch.Photo.SmallFileID, nil
}

func (c *Client) Download(fileID string) ([]byte, error) {
	var f struct {
		FilePath string `json:"file_path"`
	}
	if err := c.call(context.Background(), "getFile", map[string]any{"file_id": fileID}, &f); err != nil {
		return nil, err
	}
	resp, err := c.http.Get(fmt.Sprintf("%s/file/bot%s/%s", c.base, c.token, f.FilePath))
	if err != nil {
		return nil, c.clean(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("pobieranie pliku: HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 2<<20))
}

// clean usuwa token z komunikatu błędu (net/http wstawia do niego pełny adres żądania).
func (c *Client) clean(err error) error {
	if err == nil || c.token == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), c.token, "<token>"))
}
