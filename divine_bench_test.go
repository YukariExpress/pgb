package main

import (
	"testing"

	"github.com/go-telegram/bot/models"
)

// oldGetOmen is getOmen before the divination draw was unrolled.
func oldGetOmen(r uint64) string {
	o := r % 16
	switch {
	case 9 <= o:
		return "吉"
	case o < 7:
		return "凶"
	default:
		return ""
	}
}

// oldGetMultiplier is getMultiplier before the divination draw was unrolled.
func oldGetMultiplier(r uint64) string {
	m := r % 1024
	switch {
	case m < 1:
		return "极小"
	case 1 <= m && m < 11:
		return "超小"
	case 11 <= m && m < 56:
		return "特小"
	case 56 <= m && m < 176:
		return "甚小"
	case 176 <= m && m < 386:
		return "小"
	case 386 <= m && m < 638:
		return ""
	case 638 <= m && m < 848:
		return "大"
	case 848 <= m && m < 968:
		return "甚大"
	case 968 <= m && m < 1013:
		return "特大"
	case 1013 <= m && m < 1023:
		return "超大"
	default: // m >= 1023
		return "极大"
	}
}

// oldDivine is divine before the divination draw was unrolled.
func oldDivine(ctx *UpdateContext) string {
	var b builder

	b.WriteStrings("所求事项: ", *ctx.Query, "\n结果: ")

	omen := oldGetOmen(ctx.Rand.Uint64())

	if omen == "" {
		b.WriteString("尚可")
	} else {
		mult := oldGetMultiplier(ctx.Rand.Uint64())
		b.WriteStrings(mult, omen)
	}

	return b.String()
}

var benchSink string

func BenchmarkResultOld(b *testing.B) {
	r := newRand([]uint64{42})
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		omen := oldGetOmen(r.Uint64())
		if omen == "" {
			benchSink = "尚可"
		} else {
			benchSink = oldGetMultiplier(r.Uint64()) + omen
		}
	}
}

func BenchmarkResultNew(b *testing.B) {
	r := newRand([]uint64{42})
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		benchSink = getDivination(r.Uint64())
	}
}

func BenchmarkDivineOld(b *testing.B) {
	query := "问题"
	ctx := &UpdateContext{Rand: newRand([]uint64{42}), Query: &query}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		benchSink = oldDivine(ctx)
	}
}

func BenchmarkDivineNew(b *testing.B) {
	query := "问题"
	ctx := &UpdateContext{Rand: newRand([]uint64{42}), Query: &query}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		benchSink = divine(ctx)
	}
}

func BenchmarkBuildInlineQueryResults(b *testing.B) {
	user := &models.User{ID: 42, LanguageCode: "zh"}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		buildInlineQueryResults(user, "问题")
	}
}
