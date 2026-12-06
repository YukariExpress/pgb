package main

import (
	"bytes"
	"encoding/json"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteStrings(t *testing.T) {
	tests := []struct {
		name     string
		input    []string
		expected string
	}{
		{
			name:     "single string",
			input:    []string{"hello"},
			expected: "hello",
		},
		{
			name:     "multiple strings",
			input:    []string{"hello", " ", "world"},
			expected: "hello world",
		},
		{
			name:     "empty strings",
			input:    []string{"", "", ""},
			expected: "",
		},
		{
			name:     "mixed strings",
			input:    []string{"foo", "", "bar"},
			expected: "foobar",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b builder
			b.WriteStrings(tt.input...)
			assert.Equal(t, tt.expected, b.String())
		})
	}
}
func TestXoroshiro128plus(t *testing.T) {
	// Outputs of pure-rand's xoroshiro128plusFromState for the same state.
	tests := []struct {
		name     string
		state    [4]uint32
		expected []int32
	}{
		{
			name:     "small state",
			state:    [4]uint32{1, 2, 3, 4},
			expected: []int32{6, 33947718, 612440710, -666478458, -1502767918, 1374267293},
		},
		{
			name:     "extreme state",
			state:    [4]uint32{0xffffffff, 0x80000000, 0x7fffffff, 0x12345678},
			expected: []int32{-1842063752, -994858599, 195349919, 364935918, -1426472104, 2127890306},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newXoroshiro128plus(tt.state)
			for i, v := range tt.expected {
				assert.Equal(t, v, r.next(), "draw %d", i)
			}
		})
	}
}

func TestUniformInt(t *testing.T) {
	// Outputs of pure-rand's uniformInt for the same draws.
	r := newXoroshiro128plus([4]uint32{1, 2, 3, 4})
	assert.Equal(t, 6, uniformInt(r, 0, 7))
	assert.Equal(t, 70, uniformInt(r, 0, divinationTotal-1))
	assert.Equal(t, 0, uniformInt(r, 0, 2))
	assert.Equal(t, 7, uniformInt(r, 5, 10))
	assert.Equal(t, 715730, uniformInt(r, 0, 999999))

	assert.Panics(t, func() { uniformInt(r, 1, 0) })
	assert.Panics(t, func() { uniformInt(r, 0, 1<<32) })
}

func TestPiaFormat(t *testing.T) {
	r := newXoroshiro128plus([4]uint32{1, 2, 3, 4})
	query := "hello"
	ctx := &UpdateContext{
		Rand:  r,
		Query: &query,
	}
	result := pia(ctx)
	assert.True(t, strings.HasPrefix(result, "Pia!"), "pia should start with Pia! prefix")
	assert.True(t, strings.HasSuffix(result, "hello"), "pia should end with query")
}

func TestDivineOutput(t *testing.T) {
	r := newXoroshiro128plus([4]uint32{5, 6, 7, 8})
	query := "question"
	ctx := &UpdateContext{
		Rand:  r,
		Query: &query,
	}
	result := divine(ctx)
	assert.Contains(t, result, "所求事项: question", "divine should contain query")
	assert.Contains(t, result, "结果: ", "divine should contain 结果: ")
}

func TestBuildInlineQueryResults(t *testing.T) {
	user := &models.User{
		ID:           42,
		IsBot:        false,
		FirstName:    "Test",
		LastName:     "",
		Username:     "",
		LanguageCode: "zh",
	}
	results := buildInlineQueryResults(user, "问题", time.Now())
	assert.Equal(t, 2, len(results), "Should return 2 results")
	if article, ok := results[0].(*models.InlineQueryResultArticle); ok {
		assert.True(t, article.Title == "求签" || article.Title == "Divination", "First result title should be '求签' or 'Divination'")
	} else {
		t.Fatalf("First result is not an InlineQueryResultArticle")
	}
}

func TestGetDivineTitle(t *testing.T) {
	// Titles from pgb.js's getDivineTitle for the same tags.
	tests := []struct {
		locale   string
		expected string
	}{
		{"zh", "求签"},
		{"zh-hans", "求签"},
		{"zh-hant", "求籤"},
		{"zh-Hant-TW", "求籤"},
		{"sr-latn", "Proricanje"},
		{"sr-cyrl", "Прорицање"},
		{"ja", "おみくじ"},
		{"ZH", "求签"},
		{"en-US", "Divination"},
		{"xx", "Divination"},
		{"", "Divination"},
		{"pt-br", "Adivinhação"},
		{"nb", "Spådom"},
	}

	for _, tt := range tests {
		t.Run(tt.locale, func(t *testing.T) {
			assert.Equal(t, tt.expected, getDivineTitle(tt.locale))
		})
	}

	_, ok := divineTitles[defaultLocale]
	assert.True(t, ok, "divineTitles must contain defaultLocale")
}

func TestBuildUpdateContext(t *testing.T) {
	userID := uint64(12345)
	query := "test-query"
	locale := "zh"
	now := time.Now()
	rctx1 := buildUpdateContext(userID, query, locale, now)
	rctx2 := buildUpdateContext(userID, query, locale, now)
	assert.NotNil(t, rctx1)
	assert.NotNil(t, rctx2)
	assert.Equal(t, *rctx1.Query, query)
	assert.Equal(t, *rctx1.Locale, locale)
	// Deterministic: first random value should be the same
	v1 := rctx1.Rand.next()
	v2 := rctx2.Rand.next()
	assert.Equal(t, v1, v2, "Random context should be deterministic for same input")
}

func TestGetUserID(t *testing.T) {
	user := &models.User{ID: 12345}
	assert.Equal(t, uint64(12345), getUserID(user))
	assert.Equal(t, uint64(0), getUserID(nil))
}

func TestGetUserLocale(t *testing.T) {
	user := &models.User{LanguageCode: "en"}
	assert.Equal(t, "en", getUserLocale(user))
	user.LanguageCode = ""
	assert.Equal(t, "zh", getUserLocale(user))
	assert.Equal(t, "zh", getUserLocale(nil))
}

func TestGetPiaPrefix(t *testing.T) {
	tests := []struct {
		name      string
		randValue int
		expected  string
	}{
		{
			name:      "dog prefix (case 0)",
			randValue: 0,
			expected:  "Pia!▼(ｏ ‵-′)ノ★ ",
		},
		{
			name:      "cat prefix (case 1)",
			randValue: 1,
			expected:  "Pia!<(=ｏ ‵-′)ノ☆ ",
		},
		{
			name:      "cat prefix (case 7)",
			randValue: 7,
			expected:  "Pia!<(=ｏ ‵-′)ノ☆ ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := getPiaPrefix(tt.randValue)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestDivinations(t *testing.T) {
	// The original odds: the omen out of 16, then for 吉 and 凶 the multiplier
	// out of 1024, following the binomial coefficients C(10, k).
	omens := map[string]int{"凶": 7, "吉": 7}
	multipliers := []string{"极小", "超小", "特小", "甚小", "小", "", "大", "甚大", "特大", "超大", "极大"}

	expected := map[string]int{"尚可": 2 * 1024}
	for omen, omenWeight := range omens {
		c := 1
		for k, mult := range multipliers {
			expected[mult+omen] = omenWeight * c
			c = c * (10 - k) / (k + 1)
		}
	}

	weights := map[string]int{}
	var total int
	for _, v := range divinations {
		weights[v.result] = v.weight
		total += v.weight
	}

	assert.Equal(t, expected, weights)
	assert.Equal(t, divinationTotal, total)
}

func TestGetDivination(t *testing.T) {
	counts := map[string]int{}
	for r := 0; r < divinationTotal; r++ {
		counts[getDivination(r)]++
	}
	for _, v := range divinations {
		assert.Equal(t, v.weight, counts[v.result], v.result)
	}

	tests := []struct {
		name      string
		randValue int
		expected  string
	}{
		{name: "first bad (value 0)", randValue: 0, expected: "极小凶"},
		{name: "last 极小凶 (value 6)", randValue: 6, expected: "极小凶"},
		{name: "first 超小凶 (value 7)", randValue: 7, expected: "超小凶"},
		{name: "last bad (value 7167)", randValue: 7167, expected: "极大凶"},
		{name: "first neutral (value 7168)", randValue: 7168, expected: "尚可"},
		{name: "last neutral (value 9215)", randValue: 9215, expected: "尚可"},
		{name: "first good (value 9216)", randValue: 9216, expected: "极小吉"},
		{name: "last good (value 16383)", randValue: 16383, expected: "极大吉"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, getDivination(tt.randValue))
		})
	}

	assert.Panics(t, func() { getDivination(divinationTotal) })
}

func TestMatchesPgbJS(t *testing.T) {
	// Results of pgb.js's buildInlineQueryResults for the same input.
	tests := []struct {
		id     int64
		query  string
		locale string
		now    int64
		title  string
		divine string
		pia    string
	}{
		{42, "问题", "zh", 1796428800000, "求签", "所求事项: 问题\n结果: 凶", "Pia!<(=ｏ ‵-′)ノ☆ 问题"},
		{42, "hello", "en", 1796428800000, "Divination", "所求事项: hello\n结果: 小凶", "Pia!<(=ｏ ‵-′)ノ☆ hello"},
		{42, "", "zh", 1796428800000, "求签", "所求事项: \n结果: 小凶", "Pia!▼(ｏ ‵-′)ノ★ "},
		{42, "问题", "zh", 1796430599999, "求签", "所求事项: 问题\n结果: 凶", "Pia!<(=ｏ ‵-′)ノ☆ 问题"},
		{42, "问题", "zh", 1796430600000, "求签", "所求事项: 问题\n结果: 小凶", "Pia!<(=ｏ ‵-′)ノ☆ 问题"},
		{123456789, "明天会下雨吗", "zh-hans", 1796428800000, "求签", "所求事项: 明天会下雨吗\n结果: 特大凶", "Pia!▼(ｏ ‵-′)ノ★ 明天会下雨吗"},
		{7, "🐱", "ja", 1700000000000, "おみくじ", "所求事项: 🐱\n结果: 吉", "Pia!▼(ｏ ‵-′)ノ★ 🐱"},
		{9007199254740991, "x", "ZH-HANT", 1796428800000, "求籤", "所求事项: x\n结果: 甚小吉", "Pia!▼(ｏ ‵-′)ノ★ x"},
	}

	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			user := &models.User{ID: tt.id, LanguageCode: tt.locale}
			results := buildInlineQueryResults(user, tt.query, time.UnixMilli(tt.now))
			require.Len(t, results, 2)
			divine := results[0].(*models.InlineQueryResultArticle)
			pia := results[1].(*models.InlineQueryResultArticle)
			assert.Equal(t, tt.title, divine.Title)
			assert.Equal(t, piaTitle, pia.Title)
			assert.Equal(t, tt.divine, divine.InputMessageContent.(*models.InputTextMessageContent).MessageText)
			assert.Equal(t, tt.pia, pia.InputMessageContent.(*models.InputTextMessageContent).MessageText)
		})
	}
}

const testSecretToken = "s3cret"

// newTestWebhook returns the webhook handler of a bot that skips getMe.
func newTestWebhook(t *testing.T, secretToken string) http.Handler {
	b, err := bot.New(
		"123:abc",
		bot.WithSkipGetMe(),
		bot.WithDefaultHandler(handler),
	)
	require.NoError(t, err)
	return webhook(b, secretToken)
}

// newTestRequest returns a webhook request with body, carrying secret in the
// secret token header unless it is nil.
func newTestRequest(path string, body []byte, secret *string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if secret != nil {
		req.Header.Set("X-Telegram-Bot-Api-Secret-Token", *secret)
	}
	return req
}

// testInlineQueryUpdate returns an update with an inline query.
func testInlineQueryUpdate(t *testing.T) []byte {
	update, err := json.Marshal(&models.Update{
		ID: 1,
		InlineQuery: &models.InlineQuery{
			ID:    "42",
			From:  &models.User{ID: 42, LanguageCode: "zh"},
			Query: "问题",
		},
	})
	require.NoError(t, err)
	return update
}

func TestWebhookReply(t *testing.T) {
	for _, path := range []string{"/", "/any/path"} {
		t.Run(path, func(t *testing.T) {
			secret := testSecretToken
			req := newTestRequest(path, testInlineQueryUpdate(t), &secret)
			w := httptest.NewRecorder()
			newTestWebhook(t, testSecretToken).ServeHTTP(w, req)

			assert.Equal(t, http.StatusOK, w.Code)

			mediaType, params, err := mime.ParseMediaType(w.Header().Get("Content-Type"))
			require.NoError(t, err)
			assert.Equal(t, "multipart/form-data", mediaType)

			form, err := multipart.NewReader(w.Body, params["boundary"]).ReadForm(1 << 20)
			require.NoError(t, err)
			assert.Equal(t, []string{"answerInlineQuery"}, form.Value["method"])
			assert.Equal(t, []string{"42"}, form.Value["inline_query_id"])

			var results []struct {
				Type  string `json:"type"`
				ID    string `json:"id"`
				Title string `json:"title"`
			}
			require.Len(t, form.Value["results"], 1)
			require.NoError(t, json.Unmarshal([]byte(form.Value["results"][0]), &results))
			assert.Equal(t, []string{"article", "article"}, []string{results[0].Type, results[1].Type})
			assert.Equal(t, []string{"divine", "pia"}, []string{results[0].ID, results[1].ID})
			assert.Equal(t, []string{"求签", "Pia"}, []string{results[0].Title, results[1].Title})
		})
	}
}

func TestWebhookIgnoresOtherUpdates(t *testing.T) {
	secret := testSecretToken
	req := newTestRequest("/", []byte(`{"update_id":2,"message":{}}`), &secret)
	w := httptest.NewRecorder()
	newTestWebhook(t, testSecretToken).ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Empty(t, w.Body.String())
}

func TestWebhookRejectsNonPost(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	newTestWebhook(t, testSecretToken).ServeHTTP(w, req)

	assert.Equal(t, http.StatusMethodNotAllowed, w.Code)
	assert.Equal(t, http.MethodPost, w.Header().Get("Allow"))
}

func TestWebhookRejectsMalformedBody(t *testing.T) {
	secret := testSecretToken
	req := newTestRequest("/", []byte("{"), &secret)
	w := httptest.NewRecorder()
	newTestWebhook(t, testSecretToken).ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestWebhookRejectsSecretToken(t *testing.T) {
	wrong, empty := "wrong", ""
	tests := []struct {
		name   string
		secret *string
	}{
		{name: "missing", secret: nil},
		{name: "wrong", secret: &wrong},
		{name: "empty", secret: &empty},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := newTestRequest("/", testInlineQueryUpdate(t), tt.secret)
			w := httptest.NewRecorder()
			newTestWebhook(t, testSecretToken).ServeHTTP(w, req)

			assert.Equal(t, http.StatusUnauthorized, w.Code)
		})
	}
}

func TestWebhookRejectsWithoutSecretToken(t *testing.T) {
	empty := ""
	req := newTestRequest("/", testInlineQueryUpdate(t), &empty)
	w := httptest.NewRecorder()
	newTestWebhook(t, "").ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}
