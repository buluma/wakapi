package data

import _ "embed"

//go:embed colors.json
var ColorsFile []byte

// AIModelRatesFile holds AI model rates vendored from Oh My CPA, see scripts/refresh_ai_model_rates.py.
//
//go:embed ai_model_rates.json
var AIModelRatesFile []byte

// AIModelRatesManualFile holds hand-maintained rates for models Oh My CPA does not price.
//
//go:embed ai_model_rates_manual.json
var AIModelRatesManualFile []byte
