// Translated from app/webfinger.py.

// Package webfinger finds the ActivityPub actor and the remote follow template of an
// account, such as "@alice@example.com", with WebFinger (RFC 7033), as Mastodon does.
package webfinger

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/nevkontakte/microblog.go/internal/httpclient"
	"github.com/nevkontakte/microblog.go/internal/urlcheck"
)

// Resource is the part of a WebFinger document (a JRD) that the callers read.
type Resource struct {
	Links []Link `json:"links"`
}

// Link is a link of a WebFinger document.
type Link struct {
	Rel      string `json:"rel"`
	Type     string `json:"type"`
	Href     string `json:"href"`
	Template string `json:"template"`
}

// xrd is the part of a host-meta document that GetWebfingerViaHostMeta reads.
type xrd struct {
	Links []xrdLink `xml:"http://docs.oasis-open.org/ns/xri/xrd-1.0 Link"`
}

type xrdLink struct {
	Rel      string `xml:"rel,attr"`
	Template string `xml:"template,attr"`
}

// lrddTemplate gives the template of the first "lrdd" link, or "" when the document has
// no such link.
func (d *xrd) lrddTemplate() string {
	for _, link := range d.Links {
		if link.Rel == "lrdd" {
			return link.Template
		}
	}
	return ""
}

// getFirst sends a GET request to each URL in turn, with the query parameters of query,
// and returns the first response with a 2xx status. It checks each URL with
// urlcheck.CheckURL first. It goes to the next URL when a URL answers 403, 404 or 410, and
// after a transport error. notFound is true when no URL answered with a 2xx status and one
// answered 403, 404 or 410; resp is nil then. A refused URL, another status (a
// *httpclient.ClientError) or a done ctx ends the loop with an error.
func getFirst(ctx context.Context, urls []string, query url.Values) (resp *httpclient.Response, notFound bool, err error) {
	// httpx.AsyncClient() has a timeout of 5 s, no retries and the proxy of the environment.
	client := httpclient.NewClient(5*time.Second, 0, true, true)
	defer client.CloseIdleConnections()

	for _, rawURL := range urls {
		// The errors of CheckURL and Client.Get name the URL, so the context here does not
		// repeat it.
		if err = urlcheck.CheckURL(ctx, rawURL); err != nil {
			return nil, false, fmt.Errorf("check the URL before the GET: %w", err)
		}
		resp, err = client.Get(ctx, rawURL, query)
		if err != nil {
			if ctx.Err() == nil && httpclient.IsHTTPError(err) {
				// The domain can be "http only", so the next URL can work.
				slog.ErrorContext(ctx, "req failed", "err", err)
				continue
			}
			return nil, false, fmt.Errorf("stop at a failed request: %w", err)
		}
		if resp.IsSuccess() {
			return resp, false, nil
		}
		switch resp.StatusCode {
		case 403, 404, 410:
			slog.ErrorContext(ctx, "HTTP error", "err", resp.RaiseForStatus())
			notFound = true
		default:
			return nil, false, fmt.Errorf("stop at an error status: %w", resp.RaiseForStatus())
		}
	}
	return nil, notFound, nil
}

// GetWebfingerViaHostMeta gives the WebFinger URL template of host, from the "lrdd" link of
// its host-meta document (RFC 6415). It tries https, then http. It returns "" when the
// host has no host-meta document, or when the document has no such link.
func GetWebfingerViaHostMeta(ctx context.Context, host string) (string, error) {
	urls := []string{
		"https://" + host + "/.well-known/host-meta",
		"http://" + host + "/.well-known/host-meta",
	}
	resp, _, err := getFirst(ctx, urls, nil)
	if err != nil {
		return "", fmt.Errorf("get the host-meta document of %s: %w", host, err)
	}
	if resp == nil {
		return "", nil
	}

	var doc xrd
	decoder := xml.NewDecoder(strings.NewReader(resp.Text()))
	// The body is already text, as in Python, where ET.fromstring(resp.text) ignores the
	// encoding that the XML declaration names. Without this reader, Decode fails on a
	// document that declares an encoding other than UTF-8.
	decoder.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	if err := decoder.Decode(&doc); err != nil {
		return "", fmt.Errorf("parse the host-meta document of %s: %w", host, err)
	}
	return doc.lrddTemplate(), nil
}

// Webfinger gives the WebFinger document of resource. The resource is an account, as
// "@alice@example.com", "alice@example.com" or "acct:alice@example.com", or the URL of
// an actor.
//
// For an account, Webfinger asks the host of the account over https, then over http. When
// the host answers 403, 404 or 410, Webfinger asks again at the WebFinger URL of the
// host-meta document of the host, if it has one. For a URL, it asks the host of the URL
// once, with the scheme of the URL.
//
// Webfinger returns nil when no host gives a document.
func Webfinger(ctx context.Context, resource string) (*Resource, error) {
	resource = strings.TrimSpace(resource)
	slog.InfoContext(ctx, fmt.Sprintf("performing webfinger resolution for %s", resource))

	var host string
	var urls []string
	if strings.HasPrefix(resource, "http://") || strings.HasPrefix(resource, "https://") {
		u, err := url.Parse(resource)
		if err != nil {
			return nil, fmt.Errorf("webfinger: parse the resource %s: %w", resource, err)
		}
		host = u.Host
		urls = []string{u.Scheme + "://" + host + "/.well-known/webfinger"}
	} else {
		account := strings.TrimPrefix(strings.TrimPrefix(resource, "acct:"), "@")
		_, h, found := strings.Cut(account, "@")
		if !found {
			return nil, fmt.Errorf("webfinger: the resource %s has no host", resource)
		}
		host = h
		urls = []string{
			"https://" + host + "/.well-known/webfinger",
			"http://" + host + "/.well-known/webfinger",
		}
		resource = "acct:" + account
	}
	query := url.Values{"resource": {resource}}

	resp, notFound, err := getFirst(ctx, urls, query)
	if err != nil {
		return nil, fmt.Errorf("webfinger %s: %w", resource, err)
	}
	if resp == nil && notFound {
		template, err := GetWebfingerViaHostMeta(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("webfinger %s: look for the WebFinger URL in host-meta: %w", resource, err)
		}
		if template == "" {
			return nil, nil
		}
		resp, _, err = getFirst(ctx, []string{template}, query)
		if err != nil {
			return nil, fmt.Errorf("webfinger %s at the URL of host-meta: %w", resource, err)
		}
	}
	if resp == nil {
		return nil, nil
	}

	var doc Resource
	if err := resp.JSON(&doc); err != nil {
		return nil, fmt.Errorf("webfinger %s: parse the document: %w", resource, err)
	}
	return &doc, nil
}

// GetRemoteFollowTemplate gives the remote follow template of resource: the URL template of
// its "http://ostatus.org/schema/1.0/subscribe" link, with "{uri}" in place of the object to
// follow. It returns "" when Webfinger finds no document, or the document has no such link.
func GetRemoteFollowTemplate(ctx context.Context, resource string) (string, error) {
	doc, err := Webfinger(ctx, resource)
	if err != nil {
		return "", fmt.Errorf("get the remote follow template of %s: %w", resource, err)
	}
	if doc == nil {
		return "", nil
	}
	for _, link := range doc.Links {
		if link.Rel == "http://ostatus.org/schema/1.0/subscribe" {
			return link.Template, nil
		}
	}
	return "", nil
}

// GetActorURL gives the URL of the ActivityPub actor of resource: the href of its "self"
// link of type "application/activity+json". It returns "" when Webfinger finds no document,
// or the document has no such link.
func GetActorURL(ctx context.Context, resource string) (string, error) {
	doc, err := Webfinger(ctx, resource)
	if err != nil {
		return "", fmt.Errorf("get the actor URL of %s: %w", resource, err)
	}
	if doc == nil {
		return "", nil
	}
	for _, link := range doc.Links {
		if link.Rel == "self" && link.Type == "application/activity+json" {
			return link.Href, nil
		}
	}
	return "", nil
}

// PORT STATUS: confidence=medium todos=0
