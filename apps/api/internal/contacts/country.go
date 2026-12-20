package contacts

import "strings"

// CountryCode reads a country as written in an export: an ISO 3166 alpha-3
// code, an alpha-2 code or an English or Indonesian name for the countries
// Indonesian businesses deal with most. ok is false when it is not
// recognised; the code is then empty.
func CountryCode(v string) (code string, ok bool) {
	k := strings.ToUpper(strings.TrimSpace(v))
	if countryCode.MatchString(k) {
		return k, true
	}
	if c, found := countryNames[k]; found {
		return c, true
	}
	return "", false
}

var countryNames = map[string]string{
	"ID": "IDN", "INDONESIA": "IDN",
	"US": "USA", "UNITED STATES": "USA", "UNITED STATES OF AMERICA": "USA", "AMERIKA SERIKAT": "USA",
	"SG": "SGP", "SINGAPORE": "SGP", "SINGAPURA": "SGP",
	"MY": "MYS", "MALAYSIA": "MYS",
	"IE": "IRL", "IRELAND": "IRL", "IRLANDIA": "IRL",
	"GB": "GBR", "UK": "GBR", "UNITED KINGDOM": "GBR", "INGGRIS": "GBR",
	"NL": "NLD", "NETHERLANDS": "NLD", "BELANDA": "NLD",
	"DE": "DEU", "GERMANY": "DEU", "JERMAN": "DEU",
	"FR": "FRA", "FRANCE": "FRA", "PRANCIS": "FRA",
	"AU": "AUS", "AUSTRALIA": "AUS",
	"JP": "JPN", "JAPAN": "JPN", "JEPANG": "JPN",
	"CN": "CHN", "CHINA": "CHN", "TIONGKOK": "CHN",
	"HK": "HKG", "HONG KONG": "HKG",
	"KR": "KOR", "SOUTH KOREA": "KOR", "KOREA SELATAN": "KOR",
	"IN": "IND", "INDIA": "IND",
	"TH": "THA", "THAILAND": "THA",
	"VN": "VNM", "VIETNAM": "VNM", "VIET NAM": "VNM",
	"PH": "PHL", "PHILIPPINES": "PHL", "FILIPINA": "PHL",
	"CA": "CAN", "CANADA": "CAN", "KANADA": "CAN",
	"AE": "ARE", "UNITED ARAB EMIRATES": "ARE", "UEA": "ARE",
}
