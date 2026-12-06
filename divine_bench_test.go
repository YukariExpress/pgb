package main

import (
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
)

var benchSink string

func BenchmarkResult(b *testing.B) {
	r := newXoroshiro128plus([4]uint32{1, 2, 3, 4})
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		benchSink = getDivination(uniformInt(r, 0, divinationTotal-1))
	}
}

func BenchmarkDivine(b *testing.B) {
	query := "问题"
	ctx := &UpdateContext{Rand: newXoroshiro128plus([4]uint32{1, 2, 3, 4}), Query: &query}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		benchSink = divine(ctx)
	}
}

func BenchmarkBuildInlineQueryResults(b *testing.B) {
	user := &models.User{ID: 42, LanguageCode: "zh"}
	now := time.Now()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		buildInlineQueryResults(user, "问题", now)
	}
}
