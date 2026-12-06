// PGB: Pythia Gata Bot
// Copyright (C) 2019-2024  Yishen Miao
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/sethvargo/go-envconfig"
)

// Config represents the configuration settings for the application. It includes
// the following fields:
//
//   - Host: The hostname or IP address where the application will run. It is
//     set via the "HOST" environment variable and defaults to "0.0.0.0".
//   - Port: The port number on which the application will listen. It is set via
//     the "PORT" environment variable and defaults to "8080".
//   - Token: A required authentication token for the application. It is set via
//     the "TOKEN" environment variable.
//   - SecretToken: The required secret token the webhook was registered with.
//     It is set via the "SECRET_TOKEN" environment variable.
type Config struct {
	Debug   bool          `env:"DEBUG, default=false"`
	Host    string        `env:"HOST, default=0.0.0.0"`
	Port    string        `env:"PORT, default=8080"`
	Timeout time.Duration `env:"TIMEOUT, default=5s"`
	Token   string        `env:"TOKEN, required"`

	SecretToken string `env:"SECRET_TOKEN, required"`
}

// UpdateContext holds the context for an update operation. It includes a random
// number generator, a query string, and a locale.
//
// Fields:
// - Rand: A pointer to the xoroshiro128+ generator used for random numbers.
// - Query: A pointer to a string representing the query to be executed.
// - Locale: A string representing the locale of the user.
type UpdateContext struct {
	Rand   *xoroshiro128plus
	Query  *string
	Locale *string
}

// builder is a custom type that embeds strings.Builder to provide additional
// functionality or methods specific to the application. It inherits all the
// methods of strings.Builder and can be used in the same way.
type builder struct {
	strings.Builder
}

// WriteStrings writes multiple strings to the builder. It takes a variadic
// parameter of strings and writes each one sequentially using the WriteString
// method.
//
// Parameters:
//
//	strs - a variadic list of strings to be written to the builder.
func (b *builder) WriteStrings(strs ...string) {
	for _, s := range strs {
		b.WriteString(s)
	}
}

// xoroshiro128plus is the xoroshiro128+ generator as pure-rand implements it
// on 32-bit halves, so that pgb and pgb.js draw the same numbers.
type xoroshiro128plus struct {
	s01, s00, s11, s10 uint32
}

// newXoroshiro128plus creates a generator from four 32-bit words of state, in
// the order of pure-rand's xoroshiro128plusFromState.
func newXoroshiro128plus(state [4]uint32) *xoroshiro128plus {
	return &xoroshiro128plus{state[0], state[1], state[2], state[3]}
}

// next advances the generator and returns its next 32-bit output.
func (r *xoroshiro128plus) next() int32 {
	out := int32(r.s00 + r.s10)
	a0 := r.s10 ^ r.s00
	a1 := r.s11 ^ r.s01
	s00, s01 := r.s00, r.s01
	r.s00 = s00<<24 ^ s01>>8 ^ a0 ^ a0<<16
	r.s01 = s01<<24 ^ s00>>8 ^ a1 ^ (a1<<16 | a0>>16)
	r.s10 = a1<<5 ^ a0>>27
	r.s11 = a0<<5 ^ a1>>27
	return out
}

// uniformInt returns a uniformly distributed integer in [from, to], as
// pure-rand's uniformInt does for ranges of at most 2^32 values: it rejects
// outputs past the largest multiple of the range size and reduces the rest.
//
// Parameters:
//   - r: The generator to draw from.
//   - from: The lower bound, included.
//   - to: The upper bound, included.
//
// Returns:
//   - An integer between from and to, both included.
func uniformInt(r *xoroshiro128plus, from, to int) int {
	size := uint64(to-from) + 1
	if to < from || size > 1<<32 {
		panic("uniformInt range must hold between 1 and 2^32 values")
	}

	limit := uint64(1 << 32)
	if size > 2 {
		limit = limit / size * size
	}

	v := uint64(int64(r.next()) + 1<<31)
	for v >= limit {
		v = uint64(int64(r.next()) + 1<<31)
	}

	return int(v%size) + from
}

// getPiaPrefix returns the pia prefix for a roll in [0, 7]. There is a 1 in 8
// chance to summon a dog and a 7 in 8 chance to summon a cat.
//
// Parameters:
//   - r: A roll in [0, 7] used to determine the prefix.
//
// Returns:
//   - A string containing the selected pia prefix.
func getPiaPrefix(r int) string {
	switch r {
	case 0:
		return "Pia!▼(ｏ ‵-′)ノ★ "
	default:
		return "Pia!<(=ｏ ‵-′)ノ☆ "
	}
}

// pia generates a string based on the provided UpdateContext.  It randomly
// selects one of two possible pia (slap) actions performed by either a dog or a
// cat and appends the query from the context. There is a 1 in 8 chance to
// summon a dog and a 7 in 8 chance to summon a cat.
//
// Parameters:
//   - ctx: A pointer to an UpdateContext containing the query and random number
//     generator.
//
// Returns:
//   - A string that includes a randomly selected pia prefix and the query from
//     the context.
func pia(ctx *UpdateContext) string {
	var b builder

	b.WriteString(getPiaPrefix(uniformInt(ctx.Rand, 0, 7)))
	b.WriteString(*ctx.Query)

	return b.String()
}

// divinations lists every divination result with its weight out of 16384.
//
// The weights unroll the original two-step draw into a single draw. Originally,
// the omen was drawn out of 16:
//   - 凶 (bad): 0-6 (7/16 chance = 43.75%)
//   - "" (neutral/尚可): 7-8 (2/16 chance = 12.5%)
//   - 吉 (good): 9-15 (7/16 chance = 43.75%)
//
// Then, for 吉 and 凶 only, the multiplier was drawn out of 1024, following the
// binomial coefficients C(10, k) for k = 0 to 10:
//   - 极小 (extremely small): 0-0 (1/1024 chance)
//   - 超小 (super small): 1-10 (10/1024 chance)
//   - 特小 (ultra small): 11-55 (45/1024 chance)
//   - 甚小 (very small): 56-175 (120/1024 chance)
//   - 小 (small): 176-385 (210/1024 chance)
//   - "" (neutral): 386-637 (252/1024 chance)
//   - 大 (large): 638-847 (210/1024 chance)
//   - 甚大 (very large): 848-967 (120/1024 chance)
//   - 特大 (ultra large): 968-1012 (45/1024 chance)
//   - 超大 (super large): 1013-1022 (10/1024 chance)
//   - 极大 (extremely large): 1023+ (1/1024 chance)
//
// The joint probability of each result, out of 16 * 1024 = 16384, is thus:
//   - 尚可: 2/16 = 2048/16384 (12.5%)
//   - each multiplier of 吉 or 凶: 7/16 * C(10, k)/1024 = 7 * C(10, k)/16384,
//     that is 7, 70, 315, 840, 1470, 1764, 1470, 840, 315, 70, and 7 from 极小
//     to 极大.
var divinations = []struct {
	weight int
	result string
}{
	{7, "极小凶"},
	{70, "超小凶"},
	{315, "特小凶"},
	{840, "甚小凶"},
	{1470, "小凶"},
	{1764, "凶"},
	{1470, "大凶"},
	{840, "甚大凶"},
	{315, "特大凶"},
	{70, "超大凶"},
	{7, "极大凶"},
	{2048, "尚可"},
	{7, "极小吉"},
	{70, "超小吉"},
	{315, "特小吉"},
	{840, "甚小吉"},
	{1470, "小吉"},
	{1764, "吉"},
	{1470, "大吉"},
	{840, "甚大吉"},
	{315, "特大吉"},
	{70, "超大吉"},
	{7, "极大吉"},
}

// divinationTotal is the sum of the weights of all divination results.
const divinationTotal = 16384

// getDivination determines the divination result for a roll in
// [0, divinationTotal - 1]. Each result covers a run of consecutive rolls as
// long as its weight.
//
// Parameters:
//   - r: A roll in [0, divinationTotal - 1] used to determine the result.
//
// Returns:
//   - A string containing the result ("尚可", "大吉", "极小凶", etc.).
func getDivination(r int) string {
	d := r
	for _, v := range divinations {
		if d < v.weight {
			return v.result
		}
		d -= v.weight
	}
	panic(fmt.Sprintf("roll %d out of range", r))
}

// divine generates a divination result based on the provided UpdateContext. It
// constructs a string that includes the query and the result of the divination.
// The result is determined by generating a random number and mapping it to
// one of the outcomes in divinations: "尚可" (neutral), or "吉" (good) or "凶"
// (bad) with varying degrees of intensity.
//
// Parameters:
//   - ctx: A pointer to an UpdateContext which contains the query and a random
//     number generator.
//
// Returns:
//   - A string representing the divination result.
func divine(ctx *UpdateContext) string {
	var b builder

	b.WriteStrings(
		"所求事项: ", *ctx.Query,
		"\n结果: ", getDivination(uniformInt(ctx.Rand, 0, divinationTotal-1)),
	)

	return b.String()
}

func main() {
	var conf Config

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	if err := envconfig.Process(ctx, &conf); err != nil {
		log.Fatal(err)
	}

	opts := []bot.Option{
		bot.WithDefaultHandler(handler),
		bot.WithCheckInitTimeout(conf.Timeout),
	}

	if conf.Debug {
		opts = append(opts, bot.WithDebug())
	}

	if b, err := bot.New(conf.Token, opts...); nil != err {
		panic(err)
	} else {
		http.ListenAndServe(
			net.JoinHostPort(conf.Host, conf.Port),
			webhook(b, conf.SecretToken),
		)
	}
}

// hasSecretToken reports whether a request carries the webhook secret token in
// the X-Telegram-Bot-Api-Secret-Token header. An empty secret token never
// matches.
//
// Parameters:
//   - req: the incoming webhook request.
//   - secretToken: the secret token the webhook was registered with.
//
// Returns:
//   - true if the request carries the secret token.
func hasSecretToken(req *http.Request, secretToken string) bool {
	got := req.Header.Get("X-Telegram-Bot-Api-Secret-Token")
	return secretToken != "" &&
		subtle.ConstantTimeCompare([]byte(got), []byte(secretToken)) == 1
}

// webhook wraps the webhook reply handler of a bot as pgb.js answers requests:
// anything but POST gets 405 Method Not Allowed, and a request without the
// secret token gets 401 Unauthorized.
//
// Parameters:
//   - b: the bot whose webhook reply handler answers the update.
//   - secretToken: the secret token the webhook was registered with.
//
// Returns:
//   - the HTTP handler for the webhook.
func webhook(b *bot.Bot, secretToken string) http.Handler {
	reply := b.WebhookReplyHandler()
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		if !hasSecretToken(req, secretToken) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		reply(w, req)
	})
}

// getUserID extracts the user ID as uint64 from a models.User pointer. Returns
// 0 if the user is nil.
//
// Parameters:
//   - user: pointer to a models.User struct.
//
// Returns:
//   - userID: the user's ID as uint64, or 0 if user is nil.
func getUserID(user *models.User) uint64 {
	if user != nil {
		return uint64(user.ID)
	}
	return 0
}

// getUserLocale extracts the language code from a models.User pointer. Returns
// "zh" if the user is nil or the language code is empty.
//
// Parameters:
//   - user: pointer to a models.User struct.
//
// Returns:
//   - locale: the user's language code, or "zh" as default.
func getUserLocale(user *models.User) string {
	if user != nil && user.LanguageCode != "" {
		return user.LanguageCode
	}
	return "zh"
}

// buildUpdateContext creates an UpdateContext for a given user ID, query, and
// locale. It generates a deterministic xoroshiro128+ generator whose state is
// the first 16 bytes of the SHA-256 hash of the user ID, the start of the
// current 30-minute window, and the query, read as four big-endian words.
//
// Parameters:
//   - userID: the user's ID as uint64.
//   - queryText: the query string.
//   - locale: the user's locale string.
//   - now: the current time.
//
// Returns:
//   - pointer to an UpdateContext struct.
func buildUpdateContext(userID uint64, queryText, locale string, now time.Time) *UpdateContext {
	h := sha256.New()
	_ = binary.Write(h, binary.LittleEndian, userID)
	_ = binary.Write(h, binary.LittleEndian, now.Truncate(30*time.Minute).Unix())
	_ = binary.Write(h, binary.LittleEndian, []byte(queryText))
	sum := h.Sum(nil)
	var state [4]uint32
	for i := range state {
		state[i] = binary.BigEndian.Uint32(sum[4*i:])
	}
	return &UpdateContext{
		Rand:   newXoroshiro128plus(state),
		Query:  &queryText,
		Locale: &locale,
	}
}

// buildInlineQueryResults generates the inline query results for a given user
// and query text. It determines the locale and user ID, builds the
// UpdateContext, and returns the results.
//
// Parameters:
//   - user: pointer to a models.User struct (may be nil).
//   - queryText: the query string.
//   - now: the current time.
//
// Returns:
//   - slice of models.InlineQueryResult containing the divine and pia articles.
func buildInlineQueryResults(user *models.User, queryText string, now time.Time) []models.InlineQueryResult {
	locale := getUserLocale(user)
	userID := getUserID(user)

	rctx := buildUpdateContext(userID, queryText, locale, now)

	results := []models.InlineQueryResult{
		&models.InlineQueryResultArticle{
			ID:    "divine",
			Title: getDivineTitle(locale),
			InputMessageContent: &models.InputTextMessageContent{
				MessageText: divine(rctx),
			},
		},
		&models.InlineQueryResultArticle{
			ID:    "pia",
			Title: piaTitle,
			InputMessageContent: &models.InputTextMessageContent{
				MessageText: pia(rctx),
			},
		},
	}
	return results
}

// handler processes an incoming inline query from a bot and generates a
// response.  It uses the query details and current time to create a unique
// context for the query, then generates a set of inline query results based on
// this context and returns them in the webhook response.
//
// Parameters:
//   - ctx: The context for the request, used for cancellation and deadlines.
//   - b: The bot instance handling the request.
//   - update: The update containing the inline query to be processed.
//
// The function performs the following steps:
//  1. Checks if the update contains an inline query. If not, it returns
//     immediately.
//  2. Creates a SHA-256 hash based on the user's ID, current time truncated to
//     30 minutes, and the query text.
//  3. Uses the hash as the state of a xoroshiro128+ generator.
//  4. Creates an UpdateContext with the random number generator and query text.
//  5. Generates a set of inline query results using the UpdateContext.
//  6. Answers the inline query with the generated results in the webhook
//     response, instead of making a request to the Bot API.
func handler(ctx context.Context, b *bot.Bot, update *models.Update) {
	if update.InlineQuery == nil {
		return
	}
	user := update.InlineQuery.From
	queryText := update.InlineQuery.Query
	results := buildInlineQueryResults(user, queryText, time.Now())
	if err := b.WebhookReply(
		ctx,
		"answerInlineQuery",
		&bot.AnswerInlineQueryParams{
			InlineQueryID: update.InlineQuery.ID,
			Results:       results,
		},
	); err != nil {
		log.Print(err)
	}
}
