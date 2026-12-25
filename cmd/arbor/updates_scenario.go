//go:build arbor_scenario

package main

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"os"

	"github.com/michaelnkr808/arbor/internal/selfupdate"
)

func init() {
	updatesForTest = func(u *selfupdate.Updater) {
		from := os.Getenv("ARBOR_SCENARIO_UPDATE_FROM")
		if from == "" {
			return
		}
		pem, err := os.ReadFile(os.Getenv("ARBOR_SCENARIO_UPDATE_CERT"))
		if err != nil {
			return
		}
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM(pem)
		u.From, u.Off = from, ""
		u.Client = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	}
}
