package kinds

import ateapi "go.ate.dev/substrate/api/ateapi/v1"

const listPageSize = 1000

// listPages reads every page until the server returns no next token. An
// empty page that carries a token continues.
func listPages[T any](page func(*ateapi.ListOptions) ([]T, string, error)) ([]T, error) {
	var out []T
	tok := ""
	for {
		items, next, err := page(&ateapi.ListOptions{PageSize: listPageSize, PageToken: tok})
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
		if tok = next; tok == "" {
			return out, nil
		}
	}
}
