package certherder

import (
	"fmt"
	"maps"
)

const redacted = "[REDACTED]"

// format prints v, a copy without methods and secrets, as the verb asks.
func format(f fmt.State, verb rune, v any) {
	_, _ = fmt.Fprintf(f, fmt.FormatString(f, verb), v)
}

func redact(s *string) {
	if *s != "" {
		*s = redacted
	}
}

// Format hides the values of default headers, which may hold a key.
func (c Configuration) Format(f fmt.State, verb rune) {
	type plain Configuration
	c.DefaultHeader = maps.Clone(c.DefaultHeader)
	for name := range c.DefaultHeader {
		c.DefaultHeader[name] = redacted
	}
	format(f, verb, plain(c))
}

// Format prints the server's address only: the configuration inside may hold a
// key in a default header, which fmt would show. [Client] has this method too.
func (c APIClient) Format(f fmt.State, _ rune) {
	server := ""
	if c.cfg != nil && len(c.cfg.Servers) > 0 {
		server = c.cfg.Servers[0].URL
	}
	_, _ = fmt.Fprintf(f, "certherder.APIClient(%s)", server)
}

// Format hides the content, which may be a private key.
func (o FileInput) Format(f fmt.State, verb rune) {
	type plain FileInput
	redact(&o.Content)
	o.AdditionalProperties = nil
	format(f, verb, plain(o))
}

// Format hides the passwords.
func (o ImportInput) Format(f fmt.State, verb rune) {
	type plain ImportInput
	if len(o.Passwords) > 0 {
		o.Passwords = []string{redacted}
	}
	o.AdditionalProperties = nil
	format(f, verb, plain(o))
}

// Format hides the passwords.
func (o VersionInput) Format(f fmt.State, verb rune) {
	type plain VersionInput
	if len(o.Passwords) > 0 {
		o.Passwords = []string{redacted}
	}
	o.AdditionalProperties = nil
	format(f, verb, plain(o))
}

// Format hides the password.
func (o RootKeyExportInput) Format(f fmt.State, verb rune) {
	type plain RootKeyExportInput
	redact(&o.Password)
	o.AdditionalProperties = nil
	format(f, verb, plain(o))
}

// String hides the password. PFXInput has a field Format, so it cannot have the
// method of the others.
func (o PFXInput) String() string {
	type plain PFXInput
	redact(&o.Password)
	return fmt.Sprintf("%+v", plain(o))
}

// GoString hides the password.
func (o PFXInput) GoString() string {
	return o.String()
}
