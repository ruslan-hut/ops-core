package influence

import "encoding/json"

// The sealed value is the delivery block as JSON. It is a shape of ours, not
// of the database's: Mongo never sees the fields, so they can change without
// a migration — only the seal has to be readable.

func encodeShipping(s Shipping) (string, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func decodeShipping(plain string, out *Shipping) error {
	return json.Unmarshal([]byte(plain), out)
}
