package data

import _ "embed"

//go:embed colors.json
var ColorsFile []byte

// AIModelRatesFile holds AI model rates vendored from Oh My CPA, see scripts/refresh_ai_model_rates.py.
//
//go:embed ai_model_rates.json
var AIModelRatesFile []byte
