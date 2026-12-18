package main

import "testing"

func TestDouyinShareLinks(t *testing.T) {
	for _, id := range []string{"Wi_R3T_yH0o", "abc-123", "AzJuA9Rl9eE"} {
		want := "https://v.douyin.com/" + id + "/"
		if got := reDouyin.FindString("复制打开抖音 " + want + " :1pm"); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
