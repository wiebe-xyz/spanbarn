package auth

// OwnerOrganization is the organization of the owner, the first of the
// configured ones. Its members read every project; the others read only the
// projects that list them (#557).
func (c *OIDCClient) OwnerOrganization() string {
	if len(c.cfg.RequiredOrganizationIDs) == 0 {
		return ""
	}
	return c.cfg.RequiredOrganizationIDs[0]
}
