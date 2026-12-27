// Package soundgasm reads performers' pages on soundgasm.net and finds the
// recording a file name stands for.
package soundgasm

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gamingeek999/silo-plugin-metadata-soundgasm/internal/web"
)

const Base = "https://soundgasm.net"

type Recording struct {
	User        string
	Slug        string
	Title       string
	Description string
	Plays       int
}

func (r *Recording) ID() string { return r.User + "/" + r.Slug }

type Profile struct {
	User       string
	Recordings []Recording // as the page lists them
}

// load is a performer's page, being fetched until done is closed.
type load struct {
	done    chan struct{}
	profile *Profile
	err     error
	until   time.Time
}

type Client struct {
	site  *web.Site
	mu    sync.Mutex
	cache map[string]*load
}

const (
	cacheTime = time.Hour
	cacheSize = 200
	loadTime  = 2 * time.Minute
	// Silo gives a plugin 30 seconds to answer.
	answerTime = 25 * time.Second
)

func New(base string, gap time.Duration) *Client {
	return &Client{site: web.New(base, gap), cache: map[string]*load{}}
}

var (
	userRE  = regexp.MustCompile(`^[A-Za-z0-9_-]{2,60}$`)
	slugRE  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,400}$`)
	entryRE = regexp.MustCompile(`(?s)<div class="sound-details"><a href="[^"]*/u/([^/"]+)/([^/"]+)">(.*?)</a>.*?<span class="soundDescription">(.*?)</span>.*?Play Count:\s*(\d+)`)
	titleRE = regexp.MustCompile(`(?s)<div class="jp-title"[^>]*>(.*?)</div>`)
	descRE  = regexp.MustCompile(`(?s)<div class="jp-description">\s*<p[^>]*>(.*?)</p>`)
	markRE  = regexp.MustCompile(`<[^>]*>`)
)

func text(s string) string {
	s = html.UnescapeString(markRE.ReplaceAllString(s, ""))
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

// Profile returns a performer's page, or nil when there is none. The site
// shows the same empty page for a performer who has nothing public.
//
// The site can take longer over a long page than Silo waits for an answer, so
// the page keeps loading after ctx ends and is there when Silo asks again.
func (c *Client) Profile(ctx context.Context, user string) (*Profile, error) {
	if !userRE.MatchString(user) {
		return nil, nil
	}
	key := strings.ToLower(user)
	c.mu.Lock()
	l := c.cache[key]
	if l == nil || l.finished() && (l.err != nil || time.Now().After(l.until)) {
		if len(c.cache) >= cacheSize {
			clear(c.cache)
		}
		l = &load{done: make(chan struct{})}
		c.cache[key] = l
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), loadTime)
			defer cancel()
			l.profile, l.err = c.fetch(ctx, user)
			l.until = time.Now().Add(cacheTime)
			close(l.done)
		}()
	}
	c.mu.Unlock()
	select {
	case <-l.done:
		return l.profile, l.err
	case <-ctx.Done():
	case <-time.After(answerTime):
	}
	return nil, fmt.Errorf("soundgasm is still sending the page of %s", user)
}

func (l *load) finished() bool {
	select {
	case <-l.done:
		return true
	default:
		return false
	}
}

func (c *Client) fetch(ctx context.Context, user string) (*Profile, error) {
	page, err := c.site.Do(ctx, http.MethodGet, "/u/"+user, nil, nil)
	if errors.Is(err, web.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("soundgasm: %w", err)
	}
	if !strings.Contains(page, "<title>soundgasm.net</title>") {
		return nil, errors.New("soundgasm sent something other than a performer's page")
	}
	var p *Profile
	for _, m := range entryRE.FindAllStringSubmatch(page, -1) {
		if p == nil {
			p = &Profile{User: user}
			if strings.EqualFold(m[1], user) && m[1] != strings.ToLower(m[1]) {
				p.User = m[1] // as the performer spells it
			}
		}
		plays, _ := strconv.Atoi(m[5])
		p.Recordings = append(p.Recordings, Recording{User: p.User, Slug: m[2], Title: text(m[3]), Description: text(m[4]), Plays: plays})
	}
	return p, nil
}

// loaded is a performer's page if it is already here.
func (c *Client) loaded(user string) *Profile {
	c.mu.Lock()
	defer c.mu.Unlock()
	if l := c.cache[strings.ToLower(user)]; l != nil && l.finished() && time.Now().Before(l.until) {
		return l.profile
	}
	return nil
}

// Recording returns one recording, or nil when it is gone.
func (c *Client) Recording(ctx context.Context, user, slug string) (*Recording, error) {
	if !userRE.MatchString(user) || !slugRE.MatchString(slug) {
		return nil, nil
	}
	if p := c.loaded(user); p != nil {
		for i := range p.Recordings {
			if strings.EqualFold(p.Recordings[i].Slug, slug) {
				return &p.Recordings[i], nil
			}
		}
	}
	page, err := c.site.Do(ctx, http.MethodGet, "/u/"+user+"/"+slug, nil, nil)
	if errors.Is(err, web.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("soundgasm: %w", err)
	}
	m := titleRE.FindStringSubmatch(page)
	if m == nil {
		return nil, errors.New("soundgasm sent something other than a recording's page")
	}
	r := &Recording{User: user, Slug: slug, Title: text(m[1])}
	if m := descRE.FindStringSubmatch(page); m != nil {
		r.Description = text(m[1])
	}
	return r, nil
}

// ---- names ----

var apostrophes = strings.NewReplacer("'", "", "’", "", "‘", "", "`", "", "_", " ")

// Words are the words of a title in lower case, without punctuation.
func Words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(apostrophes.Replace(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Similarity is 1 for the same words and 0 for none in common.
func Similarity(a, b string) float64 {
	x, y := Words(a), Words(b)
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	count := map[string]int{}
	for _, w := range x {
		count[w]++
	}
	shared := 0
	for _, w := range y {
		if count[w] > 0 {
			count[w]--
			shared++
		}
	}
	return 2 * float64(shared) / float64(len(x)+len(y))
}

// Query is what a search text may stand for.
type Query struct {
	Users []string // spellings to try, likeliest first
	Slug  string   // from a link
	Title string   // of a recording; "" asks for the performer
}

var (
	linkRE       = regexp.MustCompile(`(?i)soundgasm\.net/(?:u|user)/([A-Za-z0-9_-]+)(?:/([A-Za-z0-9_-]+))?`)
	resolutionRE = regexp.MustCompile(`(?i)[\s_]+\d{3,4}p$`)
	prefixRE     = regexp.MustCompile(`^(.{2,40}?)\s+-\s+(.+)$`)
)

// maxNameWords is how long a performer's name can be.
const maxNameWords = 4

// spellings are the user names a written name may stand for: Silo and most
// file systems leave "Jane_Sample" as "Jane Sample".
func spellings(name string) []string {
	f := strings.Fields(name)
	var out []string
	for _, sep := range []string{"_", "-", ""} {
		if u := strings.Join(f, sep); userRE.MatchString(u) && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}

// dropName takes a performer's name off the end of a title.
func dropName(title, name string) string {
	t, n := strings.Fields(title), strings.Fields(name)
	for len(t) > len(n) && sameName(strings.Join(t[len(t)-len(n):], " "), name) {
		t = t[:len(t)-len(n)]
	}
	return strings.Join(t, " ")
}

func sameName(a, b string) bool {
	return strings.Join(Words(a), "") == strings.Join(Words(b), "")
}

// Parse takes a search text apart. Silo sends an item's title and then its
// author, so a performer's own item arrives as "sample sample".
func Parse(s string) Query {
	if m := linkRE.FindStringSubmatch(s); m != nil {
		return Query{Users: []string{m[1]}, Slug: m[2]}
	}
	s = strings.Join(strings.Fields(s), " ")
	s = resolutionRE.ReplaceAllString(s, "")
	if m := prefixRE.FindStringSubmatch(s); m != nil {
		if users := spellings(m[1]); len(users) > 0 {
			return Query{Users: users, Title: resolutionRE.ReplaceAllString(dropName(m[2], m[1]), "")}
		}
	}
	f := strings.Fields(s)
	for n := len(f) / 2; n > 0; n-- {
		name := strings.Join(f[len(f)-n:], " ")
		if rest := strings.Join(f[:len(f)-n], " "); n <= maxNameWords && len(f) == 2*n && sameName(rest, name) {
			return Query{Users: spellings(name)}
		}
	}
	if len(f) <= maxNameWords {
		return Query{Users: spellings(s)}
	}
	// "Title performer", the way downloaders end a name. The name may be
	// there twice, once from the author.
	last := f[len(f)-1]
	q := Query{Users: spellings(last), Title: resolutionRE.ReplaceAllString(dropName(s, last), "")}
	q.Title = dropName(q.Title, last)
	return q
}

// same reports whether a listed title is the one in a file name, which may be
// cut short.
func same(name, listed string) bool {
	a, b := Words(name), Words(listed)
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	if slices.Equal(a, b) {
		return true
	}
	if len(a) >= 4 && Similarity(name, listed) >= 0.9 {
		return true
	}
	// Cut in the middle of a word, perhaps: "[Real org....".
	cut := strings.HasSuffix(strings.TrimSpace(name), "..") || len(name) >= 90
	if cut && len(a) > 5 && len(b) >= len(a) {
		n := len(a) - 1
		return slices.Equal(a[:n], b[:n]) && strings.HasPrefix(b[n], a[n])
	}
	return false
}

// samePlain is for "Title" where the site has "[F4M] Title [Tag] [Tag]".
func samePlain(name, listed string) bool {
	a := Words(PlainTitle(name))
	return len(a) > 0 && slices.Equal(a, Words(PlainTitle(listed)))
}

// Result is a performer, or one recording of theirs.
type Result struct {
	Profile   *Profile
	Recording *Recording
}

// Find returns what a search text stands for, or nil when unsure, and similar
// recordings.
func (c *Client) Find(ctx context.Context, s string) (*Result, []Recording, error) {
	q := Parse(s)
	if q.Slug != "" {
		r, err := c.Recording(ctx, q.Users[0], q.Slug)
		if err != nil || r == nil {
			return nil, nil, err
		}
		return &Result{Recording: r}, nil, nil
	}
	for _, user := range q.Users {
		p, err := c.Profile(ctx, user)
		if err != nil {
			return nil, nil, err
		}
		if p == nil {
			continue
		}
		if q.Title == "" {
			return &Result{Profile: p}, nil, nil
		}
		var others, plain []Recording
		for i := range p.Recordings {
			if samePlain(q.Title, p.Recordings[i].Title) {
				plain = append(plain, p.Recordings[i])
			}
			if same(q.Title, p.Recordings[i].Title) {
				return &Result{Recording: &p.Recordings[i]}, nil, nil
			}
			if Similarity(q.Title, p.Recordings[i].Title) >= 0.3 {
				others = append(others, p.Recordings[i])
			}
		}
		if len(plain) == 1 { // a series may share one title
			return &Result{Recording: &plain[0]}, nil, nil
		}
		slices.SortStableFunc(others, func(a, b Recording) int {
			return cmp.Compare(Similarity(q.Title, b.Title), Similarity(q.Title, a.Title))
		})
		return nil, others[:min(len(others), 5)], nil
	}
	return nil, nil, nil
}

// ---- what is shown ----

var (
	tagRE    = regexp.MustCompile(`\[([^\[\]]{1,60})\]`)
	voiceRE  = regexp.MustCompile(`(?i)^[FMATNBX]+4[FMATNBX]+$`)
	notTagRE = regexp.MustCompile(`\bscript|\bperformed\b|\bverification\b|\bpreview\b|\bteaser\b|^tw\b|^(\w|oc)$`)
	spaceRE  = regexp.MustCompile(`\s{2,}`)
)

// PlainTitle is a title without its tags, unless nothing else is in it.
func PlainTitle(s string) string {
	t := strings.TrimSpace(spaceRE.ReplaceAllString(tagRE.ReplaceAllString(s, " "), " "))
	if len(Words(t)) == 0 {
		return s
	}
	return t
}

const maxTagLength = 28

// Tags are the bracketed tags of a recording, each once.
func (r *Recording) Tags() []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range tagRE.FindAllStringSubmatch(r.Title+" "+r.Description, -1) {
		tag := strings.Join(strings.Fields(m[1]), " ")
		key := strings.Join(Words(tag), " ")
		if key == "" || seen[key] || len(tag) > maxTagLength || strings.Trim(key, "0123456789 ") == "" ||
			strings.Contains(strings.ToLower(tag), "u/") || strings.ContainsAny(tag, `="`) || notTagRE.MatchString(key) {
			continue
		}
		seen[key] = true
		if voiceRE.MatchString(tag) {
			tag = strings.ToUpper(tag)
		} else {
			w := []rune(tag)
			w[0] = unicode.ToUpper(w[0])
			tag = string(w)
		}
		out = append(out, tag)
	}
	return out
}

// Tags are the tags on several of a performer's recordings, commonest first.
func (p *Profile) Tags() []string {
	count, shown := map[string]int{}, map[string]string{}
	var keys []string
	for i := range p.Recordings {
		for _, tag := range p.Recordings[i].Tags() {
			key := strings.Join(Words(tag), " ")
			if count[key] == 0 {
				keys, shown[key] = append(keys, key), tag
			}
			count[key]++
		}
	}
	keys = slices.DeleteFunc(keys, func(k string) bool { return count[k] < 2 && len(p.Recordings) > 3 })
	slices.SortStableFunc(keys, func(a, b string) int { return cmp.Compare(count[b], count[a]) })
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, shown[k])
	}
	return out
}

// Overview says how much a performer has published and names what is played most.
func (p *Profile) Overview() string {
	top := slices.Clone(p.Recordings)
	slices.SortStableFunc(top, func(a, b Recording) int { return cmp.Compare(b.Plays, a.Plays) })
	var b strings.Builder
	if len(top) == 1 {
		fmt.Fprintf(&b, "One recording on Soundgasm:")
	} else {
		fmt.Fprintf(&b, "%d recordings on Soundgasm. Most played:", len(top))
	}
	for _, r := range top[:min(len(top), 10)] {
		b.WriteString("\n• " + PlainTitle(r.Title))
	}
	return b.String()
}
