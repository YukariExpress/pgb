package main

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
func TestNewRand(t *testing.T) {
	tests := []struct {
		name  string
		seeds []uint64
	}{
		{
			name:  "single seed",
			seeds: []uint64{12345},
		},
		{
			name:  "multiple seeds",
			seeds: []uint64{12345, 67890, 54321},
		},
		{
			name:  "no seeds",
			seeds: []uint64{},
		},
		{
			name:  "all zero seeds",
			seeds: []uint64{0, 0, 0},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRand(tt.seeds)
			assert.NotNil(t, r)
			assert.IsType(t, &rand.Rand{}, r)
		})
	}
}
func TestNewRandDeterminism(t *testing.T) {
	r1 := newRand([]uint64{12345, 67890})
	r2 := newRand([]uint64{12345, 67890})
	assert.Equal(t, r1.Uint64(), r2.Uint64(), "newRand should be deterministic for same seeds")
}

func TestNewRandFoldsSeeds(t *testing.T) {
	seeds := []uint64{1, 2, 3, 4}
	r := newRand(seeds)
	expected := rand.New(rand.NewPCG(1^3, 2^4))
	for i := 0; i < 4; i++ {
		assert.Equal(t, expected.Uint64(), r.Uint64(), "draw %d", i)
	}
}

func TestPiaFormat(t *testing.T) {
	seed := []uint64{1}
	r := newRand(seed)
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
	seed := []uint64{2}
	r := newRand(seed)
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
	results := buildInlineQueryResults(user, "问题")
	assert.Equal(t, 2, len(results), "Should return 2 results")
	if article, ok := results[0].(*models.InlineQueryResultArticle); ok {
		assert.True(t, article.Title == "求签" || article.Title == "Divination", "First result title should be '求签' or 'Divination'")
	} else {
		t.Fatalf("First result is not an InlineQueryResultArticle")
	}
}

func TestGetLocaleTitles(t *testing.T) {
	d, p := getLocaleTitles("zh")
	assert.Equal(t, "求签", d)
	assert.Equal(t, "Pia", p)
	d, p = getLocaleTitles("en")
	assert.Equal(t, "Divination", d)
	assert.Equal(t, "Pia", p)
	d, p = getLocaleTitles("")
	assert.Equal(t, "Divination", d)
	assert.Equal(t, "Pia", p)
}

func TestBuildUpdateContext(t *testing.T) {
	userID := uint64(12345)
	query := "test-query"
	locale := "zh"
	rctx1 := buildUpdateContext(userID, query, locale)
	rctx2 := buildUpdateContext(userID, query, locale)
	assert.NotNil(t, rctx1)
	assert.NotNil(t, rctx2)
	assert.Equal(t, *rctx1.Query, query)
	assert.Equal(t, *rctx1.Locale, locale)
	// Deterministic: first random value should be the same
	v1 := rctx1.Rand.Uint64()
	v2 := rctx2.Rand.Uint64()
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
		randValue uint64
		expected  string
	}{
		{
			name:      "dog prefix (case 0)",
			randValue: 0,
			expected:  "Pia!▼(ｏ ‵-′)ノ★ ",
		},
		{
			name:      "dog prefix (case 8)",
			randValue: 8,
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
	omens := map[string]uint64{"凶": 7, "吉": 7}
	multipliers := []string{"极小", "超小", "特小", "甚小", "小", "", "大", "甚大", "特大", "超大", "极大"}

	expected := map[string]uint64{"尚可": 2 * 1024}
	for omen, omenWeight := range omens {
		c := uint64(1)
		for k, mult := range multipliers {
			expected[mult+omen] = omenWeight * c
			c = c * uint64(10-k) / uint64(k+1)
		}
	}

	weights := map[string]uint64{}
	var total uint64
	for _, v := range divinations {
		weights[v.result] = v.weight
		total += v.weight
	}

	assert.Equal(t, expected, weights)
	assert.Equal(t, uint64(divinationTotal), total)
}

func TestGetDivination(t *testing.T) {
	counts := map[string]uint64{}
	for r := uint64(0); r < divinationTotal; r++ {
		counts[getDivination(r)]++
	}
	for _, v := range divinations {
		assert.Equal(t, v.weight, counts[v.result], v.result)
	}

	tests := []struct {
		name      string
		randValue uint64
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
		{name: "wraps around to bad (value 16384)", randValue: 16384, expected: "极小凶"},
		{name: "max uint64", randValue: ^uint64(0), expected: "极大吉"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, getDivination(tt.randValue))
		})
	}
}

func TestHandlerWebhookReply(t *testing.T) {
	b, err := bot.New(
		"123:abc",
		bot.WithSkipGetMe(),
		bot.WithDefaultHandler(handler),
	)
	require.NoError(t, err)

	update, err := json.Marshal(&models.Update{
		ID: 1,
		InlineQuery: &models.InlineQuery{
			ID:    "42",
			From:  &models.User{ID: 42, LanguageCode: "zh"},
			Query: "问题",
		},
	})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(update))
	w := httptest.NewRecorder()
	b.WebhookReplyHandler()(w, req)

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
}
