package config_test

import (
	"path/filepath"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/serializer"

	"go.datum.net/object-storage/internal/config"
)

func decode(t *testing.T, fields string) config.ObjectStorageOperator {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := config.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := config.RegisterDefaults(scheme); err != nil {
		t.Fatal(err)
	}
	codecs := serializer.NewCodecFactory(scheme, serializer.EnableStrict)

	data := []byte("apiVersion: apiserver.config.miloapis.com/v1alpha1\nkind: ObjectStorageOperator\n" + fields)
	var cfg config.ObjectStorageOperator
	if err := runtime.DecodeInto(codecs.UniversalDecoder(), data, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestDiscoveryMode(t *testing.T) {
	tests := []struct {
		name, fields string
		want         config.DiscoveryMode
		wantErr      string
	}{
		{name: "left out", want: config.DiscoveryModeSingle},
		{name: "empty discovery", fields: "discovery: {}\n", want: config.DiscoveryModeSingle},
		{name: "single", fields: "discovery: {mode: single}\n", want: config.DiscoveryModeSingle},
		{name: "milo", fields: "discovery: {mode: milo}\n", want: config.DiscoveryModeMilo},
		{name: "unknown", fields: "discovery: {mode: Milo}\n", want: "Milo", wantErr: `discovery.mode is "Milo", but must be "single" or "milo"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := decode(t, tt.fields)
			if cfg.Discovery.Mode != tt.want {
				t.Errorf("mode = %q, want %q", cfg.Discovery.Mode, tt.want)
			}
			got := ""
			if err := cfg.Discovery.Validate(); err != nil {
				got = err.Error()
			}
			if got != tt.wantErr {
				t.Errorf("Validate() = %q, want %q", got, tt.wantErr)
			}
		})
	}
}

func TestDecodingEmptyOperatorConfigAppliesDefaults(t *testing.T) {
	cfg := decode(t, "")

	if cfg.MetricsServer.SecureServing == nil || !*cfg.MetricsServer.SecureServing {
		t.Errorf("MetricsServer.SecureServing = %v, want true", cfg.MetricsServer.SecureServing)
	}
	if cfg.MetricsServer.BindAddress != ":8443" {
		t.Errorf("MetricsServer.BindAddress = %q, want %q", cfg.MetricsServer.BindAddress, ":8443")
	}
	if filepath.Base(cfg.MetricsServer.TLS.CertDir) != "serving-certs" {
		t.Errorf("MetricsServer.TLS.CertDir = %q, want a serving-certs directory", cfg.MetricsServer.TLS.CertDir)
	}
	if cfg.MetricsServer.TLS.CertName != "tls.crt" || cfg.MetricsServer.TLS.KeyName != "tls.key" {
		t.Errorf("MetricsServer.TLS cert/key = %q/%q, want tls.crt/tls.key", cfg.MetricsServer.TLS.CertName, cfg.MetricsServer.TLS.KeyName)
	}
}
