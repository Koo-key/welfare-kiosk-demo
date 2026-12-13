package main

import (
	"strings"
	"testing"
)

func TestScrubRemoves(t *testing.T) {
	cases := map[string]string{
		"010 1234 5678":            "(전화번호 지움)",
		"010에 1234에 5678":          "(전화번호 지움)",
		"공일공에 일이삼사에 오육칠팔":          "(번호 지움)",
		"450312-1234567":           "(주민번호 지움)",
		"주민번호 앞자리 450312":          "(생년월일 지움)",
		"뒷자리 1234567":              "(번호 지움)",
		"생년월일 1950년 3월 12일":        "1950년 (생일 지움)",
		"오십년 삼월 십이일생":              "오십년 (생일 지움)",
		"1950.03.12":               "1950년 (생일 지움)",
		"생일은 3월 12일이에요":            "(생일 지움)",
		"제 이름은 김철수예요":              "(이름 지움)",
		"저는 남궁민수입니다":               "(이름 지움)",
		"카드번호 1234-5678-9012-3456": "(번호 지움)",
		"사오공삼일이 일이삼사오육칠":           "(번호 지움)",
	}
	for in, want := range cases {
		if got := scrub(in); !strings.Contains(got, want) {
			t.Errorf("%q → %q (기대: %q 포함)", in, got, want)
		}
	}
}

func TestScrubKeeps(t *testing.T) {
	for _, in := range []string{"1950년생이에요", "72살이에요", "병원비가 300만원 나왔어요", "1,500,000원 빚", "3월 12일에 이사했어요",
		"일이 없어서 힘들어요", "이삼일 전에 실직했어요", "일이 삼일 사이에 끝나요", "3단지 305동 살아요", "2층 3번 창구", "저는 한부모예요", "저는 임산부예요", "오십 살이요"} {
		if got := scrub(in); got != in {
			t.Errorf("%q 를 바꾸면 안 됨 → %q", in, got)
		}
	}
}

func TestSetIniValue(t *testing.T) {
	in := "# 설명\r\ndaily_limit = 300\r\nstt_daily_limit = 50\r\n"
	got := string(setIniValue([]byte(in), "daily_limit", "120"))
	if !strings.Contains(got, "daily_limit = 120\r\n") || !strings.Contains(got, "stt_daily_limit = 50") {
		t.Fatalf("daily_limit 고치기 실패: %q", got)
	}
	got = string(setIniValue([]byte("a = 1\r\n"), "stt_daily_limit", "30"))
	if got != "a = 1\r\nstt_daily_limit = 30\r\n" {
		t.Fatalf("덧붙이기 실패: %q", got)
	}
}
