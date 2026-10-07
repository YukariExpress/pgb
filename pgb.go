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
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"log"
	"math/rand/v2"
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
type Config struct {
	Debug   bool          `env:"DEBUG, default=false"`
	Host    string        `env:"HOST, default=0.0.0.0"`
	Port    string        `env:"PORT, default=8080"`
	Timeout time.Duration `env:"TIMEOUT, default=5s"`
	Token   string        `env:"TOKEN, required"`
}

// UpdateContext holds the context for an update operation. It includes a random
// number generator, a query string, and a locale.
//
// Fields:
// - Rand: A pointer to a rand.Rand instance used for generating random numbers.
// - Query: A pointer to a string representing the query to be executed.
// - Locale: A string representing the locale of the user.
type UpdateContext struct {
	Rand   *rand.Rand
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

// newRand creates a new instance of rand.Rand backed by a PCG generator, which
// is cheap to seed and only holds 128 bits of state. PCG takes two 64-bit
// seeds, so the provided seeds are folded into two by XOR-ing the seeds at even
// indices into the first and the seeds at odd indices into the second.
//
// Parameters:
//   - seeds: A slice of uint64 values used to seed the random number generator.
//
// Returns:
//   - A pointer to a new rand.Rand object seeded with the folded seed values.
func newRand(seeds []uint64) *rand.Rand {
	var s [2]uint64

	for i, v := range seeds {
		s[i%2] ^= v
	}

	return rand.New(rand.NewPCG(s[0], s[1]))
}

// getPiaPrefix returns the pia prefix based on a random value. There is a 1 in 8
// chance to summon a dog and a 7 in 8 chance to summon a cat.
//
// Parameters:
//   - r: A random uint64 value used to determine the prefix.
//
// Returns:
//   - A string containing the selected pia prefix.
func getPiaPrefix(r uint64) string {
	switch r % 8 {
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

	b.WriteString(getPiaPrefix(ctx.Rand.Uint64()))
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
	weight uint64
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

// getDivination determines the divination result based on a random value. Each
// result covers a run of consecutive values, modulo divinationTotal, as long as
// its weight. Since divinationTotal divides 2^64, every result keeps its exact
// probability.
//
// Parameters:
//   - r: A random uint64 value used to determine the result.
//
// Returns:
//   - A string containing the result ("尚可", "大吉", "极小凶", etc.).
func getDivination(r uint64) string {
	d := r % divinationTotal
	for _, v := range divinations {
		if d < v.weight {
			return v.result
		}
		d -= v.weight
	}
	panic("divination weights do not sum to divinationTotal")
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
		"\n结果: ", getDivination(ctx.Rand.Uint64()),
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
			b.WebhookReplyHandler(),
		)
	}
}

// getLocaleTitles returns the localized titles for the divine and pia results
// based on the locale string.
//
// Parameters:
//   - locale: the user's language code (e.g., "zh", "en").
//
// Returns:
//   - divineTitle: the localized title for the divination result.
//   - piaTitle: the localized title for the pia result.
func getLocaleTitles(locale string) (string, string) {
	switch locale {
	case "zh":
		return "求签", "Pia"
	default:
		return "Divination", "Pia"
	}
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
// locale. It generates a deterministic random number generator seeded by the
// user ID, time, and query.
//
// Parameters:
//   - userID: the user's ID as uint64.
//   - queryText: the query string.
//   - locale: the user's locale string.
//
// Returns:
//   - pointer to an UpdateContext struct.
func buildUpdateContext(userID uint64, queryText, locale string) *UpdateContext {
	h := sha256.New()
	_ = binary.Write(h, binary.LittleEndian, userID)
	_ = binary.Write(h, binary.LittleEndian, time.Now().Truncate(30*time.Minute).Unix())
	_ = binary.Write(h, binary.LittleEndian, []byte(queryText))
	r := bytes.NewReader(h.Sum(nil))
	seeds := make([]uint64, 4)
	_ = binary.Read(r, binary.BigEndian, &seeds)
	return &UpdateContext{
		Rand:   newRand(seeds),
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
//
// Returns:
//   - slice of models.InlineQueryResult containing the divine and pia articles.
func buildInlineQueryResults(user *models.User, queryText string) []models.InlineQueryResult {
	locale := getUserLocale(user)
	userID := getUserID(user)

	rctx := buildUpdateContext(userID, queryText, locale)
	divineTitle, piaTitle := getLocaleTitles(locale)

	results := []models.InlineQueryResult{
		&models.InlineQueryResultArticle{
			ID:    "divine",
			Title: divineTitle,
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
//  3. Uses the hash to seed a random number generator.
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
	results := buildInlineQueryResults(user, queryText)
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
