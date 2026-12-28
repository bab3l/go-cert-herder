package certherder

import (
	"encoding/base64"
	"encoding/json"
)

// Certificate returns the certificate without its latest version, the type that
// creating, patching and listing return.
func (o *CertificateDetail) Certificate() (*Certificate, error) {
	data, err := json.Marshal(o)
	if err != nil {
		return nil, err
	}
	var c Certificate
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	delete(c.AdditionalProperties, "latest_version")
	return &c, nil
}

// FileInputFromBytes is a file for an import or an upload, with data encoded as
// the API wants it.
func FileInputFromBytes(name string, data []byte) FileInput {
	return *NewFileInput(name, base64.StdEncoding.EncodeToString(data))
}
