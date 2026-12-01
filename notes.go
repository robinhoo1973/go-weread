package weread

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Bookmark is one WeRead highlight returned by /web/book/bookmarklist.
type Bookmark struct {
	BookmarkID   string
	ChapterUID   int
	ChapterTitle string
	Range        string
	MarkText     string
	CreateTime   int64
	ColorStyle   int
}

// Review is one private/public thought returned by /web/review/list.
type Review struct {
	ReviewID     string
	ChapterUID   int
	ChapterTitle string
	Range        string
	Abstract     string
	Content      string
	CreateTime   int64
}

// Bookmarks fetches the current highlight list. The web endpoint returns the
// whole list; the first client version does not rely on synckey deltas.
func (s *Session) Bookmarks(bookID string) ([]Bookmark, error) {
	rawURL := s.base() + "/web/book/bookmarklist?bookId=" + url.QueryEscape(bookID)
	obj, err := s.RequestJSON(rawURL, nil, s.ReaderURL(bookID, nil), true)
	if err != nil {
		return nil, err
	}
	root, _ := obj.(map[string]any)
	chapters := noteChapterTitles(root["chapters"])
	rows := noteList(root["updated"])
	out := make([]Bookmark, 0, len(rows))
	for _, row := range rows {
		m, _ := row.(map[string]any)
		if m == nil {
			continue
		}
		uid := noteInt(m["chapterUid"])
		title := chapters[uid]
		if title == "" {
			title = noteText(m["chapterTitle"], m["chapterName"])
		}
		out = append(out, Bookmark{
			BookmarkID:   noteText(m["bookmarkId"], m["bookmarkID"]),
			ChapterUID:   uid,
			ChapterTitle: title,
			Range:        noteText(m["range"]),
			MarkText:     noteText(m["markText"]),
			CreateTime:   noteInt64(m["createTime"]),
			ColorStyle:   noteInt(m["colorStyle"]),
		})
	}
	return out, nil
}

// Reviews fetches private thoughts. Both the wrapped {"review": {...}} shape
// and a flattened fixture shape are accepted.
func (s *Session) Reviews(bookID string) ([]Review, error) {
	const pageSize = 100
	var out []Review
	seen := map[string]bool{}
	for page := 0; page < 20; page++ {
		query := fmt.Sprintf("/web/review/list?bookId=%s&listType=11&mine=1&synckey=0&maxIdx=%d&count=%d&listMode=0",
			url.QueryEscape(bookID), len(out), pageSize)
		obj, err := s.RequestJSON(s.base()+query, nil, s.ReaderURL(bookID, nil), true)
		if err != nil {
			return nil, err
		}
		root, _ := obj.(map[string]any)
		rows := noteList(root["reviews"])
		if len(rows) == 0 {
			break
		}
		added := 0
		for _, row := range rows {
			m, _ := row.(map[string]any)
			if m == nil {
				continue
			}
			if nested, ok := m["review"].(map[string]any); ok {
				m = nested
			}
			id := noteText(m["reviewId"], m["reviewID"])
			key := id
			if key == "" {
				key = fmt.Sprintf("%d:%s:%s", noteInt(m["chapterUid"]), noteText(m["range"]), noteText(m["content"]))
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			added++
			out = append(out, Review{
				ReviewID:     id,
				ChapterUID:   noteInt(m["chapterUid"]),
				ChapterTitle: noteText(m["chapterName"], m["chapterTitle"]),
				Range:        noteText(m["range"]),
				Abstract:     noteText(m["abstract"]),
				Content:      noteText(m["content"]),
				CreateTime:   noteInt64(m["createTime"]),
			})
		}
		if added == 0 || len(rows) < pageSize {
			break
		}
		if total := noteInt(root["totalCount"]); total > 0 && len(out) >= total {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ChapterUID != out[j].ChapterUID {
			return out[i].ChapterUID < out[j].ChapterUID
		}
		if out[i].Range != out[j].Range {
			return noteRangeStart(out[i].Range) < noteRangeStart(out[j].Range)
		}
		return out[i].CreateTime < out[j].CreateTime
	})
	return out, nil
}

func noteList(v any) []any {
	if list, ok := v.([]any); ok {
		return list
	}
	return nil
}

func noteChapterTitles(v any) map[int]string {
	out := map[int]string{}
	for _, row := range noteList(v) {
		m, _ := row.(map[string]any)
		if m == nil {
			continue
		}
		uid := noteInt(m["chapterUid"])
		if uid != 0 {
			out[uid] = noteText(m["title"], m["chapterTitle"])
		}
	}
	return out
}

func noteText(values ...any) string {
	for _, v := range values {
		switch x := v.(type) {
		case string:
			if strings.TrimSpace(x) != "" {
				return x
			}
		case fmt.Stringer:
			if s := strings.TrimSpace(x.String()); s != "" {
				return s
			}
		}
	}
	return ""
}

func noteInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case float32:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	}
	return 0
}

func noteInt64(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int:
		return int64(x)
	case int64:
		return x
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}

func noteRangeStart(rng string) int {
	part := strings.SplitN(rng, "-", 2)[0]
	n, _ := strconv.Atoi(strings.TrimSpace(part))
	return n
}
