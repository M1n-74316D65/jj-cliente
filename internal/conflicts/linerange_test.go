package conflicts_test

import (
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/conflicts"
)

func TestRevertLineRange(t *testing.T) {
	tests := []struct {
		name string
		old  string
		new  string
		sel  conflicts.LineRange
		want string
	}{
		{
			name: "pure_add_partial",
			old:  "top\nbottom\n",
			new:  "top\nadd1\nadd2\nadd3\nbottom\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 2, End: 2},
			want: "top\nadd1\nadd3\nbottom\n",
		},
		{
			name: "pure_add_full_hunk",
			old:  "top\nbottom\n",
			new:  "top\nadd1\nadd2\nbottom\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 1, End: 2},
			want: "top\nbottom\n",
		},
		{
			name: "pure_delete_partial_on_old",
			old:  "top\ndel1\ndel2\ndel3\nbottom\n",
			new:  "top\nbottom\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideOld, Start: 2, End: 2},
			want: "top\ndel2\nbottom\n",
		},
		{
			name: "pure_delete_full_on_old",
			old:  "top\ndel1\ndel2\nbottom\n",
			new:  "top\nbottom\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideOld, Start: 1, End: 2},
			want: "top\ndel1\ndel2\nbottom\n",
		},
		{
			name: "pure_delete_spanned_on_new",
			old:  "top\ndel1\ndel2\nbottom\n",
			new:  "top\nbottom\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 0, End: 1},
			want: "top\ndel1\ndel2\nbottom\n",
		},
		{
			name: "one_to_one_replace_first_line",
			old:  "top\no1\no2\no3\nbottom\n",
			new:  "top\nn1\nn2\nn3\nbottom\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 1, End: 1},
			want: "top\no1\nn2\nn3\nbottom\n",
		},
		{
			name: "one_to_one_replace_middle_line",
			old:  "top\no1\no2\no3\nbottom\n",
			new:  "top\nn1\nn2\nn3\nbottom\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 2, End: 2},
			want: "top\nn1\no2\nn3\nbottom\n",
		},
		{
			name: "one_to_one_replace_last_line",
			old:  "top\no1\no2\no3\nbottom\n",
			new:  "top\nn1\nn2\nn3\nbottom\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 3, End: 3},
			want: "top\nn1\nn2\no3\nbottom\n",
		},
		{
			name: "unequal_mixed_on_new_partial",
			old:  "top\no1\no2\no3\no4\nbottom\n",
			new:  "top\nn1\nn2\nbottom\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 1, End: 1},
			want: "top\no1\no2\nn2\nbottom\n",
		},
		{
			name: "unequal_mixed_on_old_partial",
			old:  "top\no1\no2\nbottom\n",
			new:  "top\nn1\nn2\nn3\nn4\nbottom\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideOld, Start: 1, End: 1},
			want: "top\no1\nn3\nn4\nbottom\n",
		},
		{
			name: "full_hunk_via_range_including_context",
			old:  "c0\no1\no2\nc3\n",
			new:  "c0\nn1\nc3\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 0, End: 2},
			want: "c0\no1\no2\nc3\n",
		},
		{
			name: "multi_hunk_untouched_hunk_preserved",
			old:  "a\nh1_old_1\nh1_old_2\nmid1\nmid2\nh2_old\nz\n",
			new:  "a\nh1_new_1\nh1_new_2\nmid1\nmid2\nh2_new\nz\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 1, End: 1},
			want: "a\nh1_old_1\nh1_new_2\nmid1\nmid2\nh2_new\nz\n",
		},
		{
			name: "out_of_range_noop",
			old:  "a\nb\n",
			new:  "a\nx\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 99, End: 100},
			want: "a\nx\n",
		},
		{
			name: "negative_and_empty_noop",
			old:  "a\nb\n",
			new:  "a\nx\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: -1, End: 0},
			want: "a\nx\n",
		},
		{
			name: "inverted_range_noop",
			old:  "a\nb\n",
			new:  "a\nx\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 2, End: 1},
			want: "a\nx\n",
		},
		{
			name: "crlf_preserved",
			old:  "h\r\no1\r\no2\r\nt\r\n",
			new:  "h\r\nn1\r\nn2\r\nt\r\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 1, End: 1},
			want: "h\r\no1\r\nn2\r\nt\r\n",
		},
		{
			name: "missing_trailing_newline_preserved",
			old:  "h\no1\no2",
			new:  "h\nn1\nn2",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 2, End: 2},
			want: "h\nn1\no2",
		},
		{
			name: "missing_trailing_newline_interior_line_gets_eol",
			old:  "h\no1",
			new:  "h\nn1\ntail\n",
			sel:  conflicts.LineRange{Side: conflicts.LineSideNew, Start: 1, End: 1},
			want: "h\no1\ntail\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := conflicts.RevertLineRange(tc.old, tc.new, tc.sel)
			if got != tc.want {
				t.Fatalf("RevertLineRange mismatch:\ngot:  %q\nwant: %q", got, tc.want)
			}
		})
	}
}
