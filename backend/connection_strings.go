package main

import (
	"fmt"
	"net/url"
	"strings"
)

// DeriveInternalConnectionURL builds a container-network URL from reviewed
// service metadata. The returned value belongs in runtime env only.
func DeriveInternalConnectionURL(service ComposeService, user, password, database string) (string, bool) {
	host := service.Name
	switch service.Type {
	case "postgresql":
		if user == "" {
			user = database
		}
		if database == "" {
			database = user
		}
		return fmt.Sprintf("postgresql://%s:%s@%s:5432/%s", url.QueryEscape(user), url.QueryEscape(password), host, url.PathEscape(database)), true
	case "mysql":
		if user == "" {
			user = database
		}
		if database == "" {
			database = user
		}
		return fmt.Sprintf("mysql://%s:%s@%s:3306/%s", url.QueryEscape(user), url.QueryEscape(password), host, url.PathEscape(database)), true
	case "mongodb":
		return fmt.Sprintf("mongodb://%s:%s@%s:27017/%s", url.QueryEscape(user), url.QueryEscape(password), host, url.PathEscape(database)), true
	case "redis":
		if password == "" {
			return "redis://" + host + ":6379", true
		}
		return "redis://:" + url.QueryEscape(password) + "@" + host + ":6379", true
	default:
		return "", false
	}
}

func connectionEnvName(service ComposeService) string { return strings.ToUpper(service.Name) + "_URL" }
