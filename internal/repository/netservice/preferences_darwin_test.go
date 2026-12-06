//go:build darwin

package netservice

import (
	"slices"
	"testing"

	"hop/internal/model"
)

func TestParsePreferencesPlist(t *testing.T) {
	const sample = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CurrentSet</key>
	<string>/Sets/SET-1</string>
	<key>NetworkServices</key>
	<dict>
		<key>SVC-WIFI</key>
		<dict>
			<key>UserDefinedName</key>
			<string>Wi-Fi</string>
			<key>Proxies</key>
			<dict>
				<key>HTTPEnable</key>
				<integer>1</integer>
				<key>HTTPProxy</key>
				<string>127.0.0.1</string>
				<key>HTTPPort</key>
				<integer>17890</integer>
				<key>HTTPSEnable</key>
				<integer>0</integer>
				<key>ExceptionsList</key>
				<array>
					<string>localhost</string>
					<string>127.0.0.1</string>
				</array>
			</dict>
			<key>DNS</key>
			<dict>
				<key>ServerAddresses</key>
				<array>
					<string>223.5.5.5</string>
					<string>119.29.29.29</string>
				</array>
			</dict>
		</dict>
		<key>SVC-OFF</key>
		<dict>
			<key>__INACTIVE__</key>
			<integer>1</integer>
			<key>UserDefinedName</key>
			<string>Disabled Service</string>
		</dict>
		<key>SVC-TB</key>
		<dict>
			<key>UserDefinedName</key>
			<string>Thunderbolt Bridge</string>
			<key>DNS</key>
			<dict>
				<key>__INACTIVE__</key>
				<integer>1</integer>
				<key>ServerAddresses</key>
				<array>
					<string>1.1.1.1</string>
				</array>
			</dict>
		</dict>
	</dict>
	<key>Sets</key>
	<dict>
		<key>SET-1</key>
		<dict>
			<key>Network</key>
			<dict>
				<key>Global</key>
				<dict>
					<key>IPv4</key>
					<dict>
						<key>ServiceOrder</key>
						<array>
							<string>SVC-TB</string>
							<string>SVC-OFF</string>
							<string>SVC-WIFI</string>
						</array>
					</dict>
				</dict>
				<key>Service</key>
				<dict>
					<key>SVC-WIFI</key><dict/>
					<key>SVC-OFF</key><dict/>
					<key>SVC-TB</key><dict/>
				</dict>
			</dict>
		</dict>
	</dict>
</dict>
</plist>`

	services, err := parsePreferencesPlist([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(services) != 2 {
		t.Fatalf("got %d services (%+v), want 2", len(services), services)
	}
	if services[0].Name != "Thunderbolt Bridge" || len(services[0].DNS) != 0 {
		t.Errorf("services[0] = %+v, want Thunderbolt Bridge with empty DNS (inactive DNS ignored)", services[0])
	}
	wifi := services[1]
	wantHTTP := model.ProxyEndpoint{Enabled: true, Host: "127.0.0.1", Port: 17890}
	if wifi.Name != "Wi-Fi" || wifi.HTTP != wantHTTP || wifi.HTTPS.Enabled {
		t.Errorf("wifi = %+v", wifi)
	}
	if !slices.Equal(wifi.Bypass, []string{"localhost", "127.0.0.1"}) {
		t.Errorf("wifi.Bypass = %v", wifi.Bypass)
	}
	if !slices.Equal(wifi.DNS, []string{"223.5.5.5", "119.29.29.29"}) {
		t.Errorf("wifi.DNS = %v", wifi.DNS)
	}

	primary, active := parseScutilActiveServices(`<dictionary> {
  PrimaryInterface : en0
  PrimaryService : SVC-WIFI
  Router : 192.168.5.1
}
  subKey [0] = State:/Network/Service/SVC-WIFI/IPv4
  subKey [1] = State:/Network/Service/UNKNOWN/IPv6
`)
	picked := filterActiveServices(services, primary, active)
	if len(picked) != 1 || picked[0].ID != "SVC-WIFI" {
		t.Fatalf("picked = %+v, want only SVC-WIFI", picked)
	}
}
