package digest

// ChainLinkV1 is the stable input to a result's chain hash. The result digest
// covers the row itself; this form binds it to its position and predecessor.
type ChainLinkV1 struct {
	Epoch        int     `json:"epoch"`
	Sequence     int64   `json:"sequence"`
	ResultDigest string  `json:"resultDigest"`
	PreviousHash *string `json:"previousHash"`
}

// SignChainLink signs one link with the installation's active digest key.
func (k Keys) SignChainLink(link ChainLinkV1) (string, error) {
	return k.sign(link)
}

// VerifyChainLink verifies one link using the active and retired keys.
func (k Keys) VerifyChainLink(link ChainLinkV1, stored string) Status {
	return k.verify(link, stored)
}
