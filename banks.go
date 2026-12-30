package main

// bankRegion is a group of default banks, as Settings shows them.
type bankRegion struct {
	Name    string
	Domains []string
}

// defaultBanks are banks' websites greyed out of captures from the start, with
// their subdomains. They stay here, not in the settings file, which keeps
// only those the user removed (Settings.RemovedDefaultDomains): a bank added
// here reaches everyone who has not removed it.
var defaultBanks = []bankRegion{
	{"New Zealand", []string{
		"anz.co.nz", "asb.co.nz", "bnz.co.nz", "westpac.co.nz", "kiwibank.co.nz",
		"tsb.co.nz", "co-operativebank.co.nz", "heartland.co.nz",
	}},
	{"Australia", []string{
		"anz.com", "anz.com.au", "commbank.com.au", "nab.com.au", "westpac.com.au",
		"stgeorge.com.au", "bankofmelbourne.com.au", "banksa.com.au", "ing.com.au",
		"macquarie.com.au", "suncorp.com.au", "bendigobank.com.au", "ubank.com.au",
	}},
	{"United Kingdom and Ireland", []string{
		"barclays.co.uk", "hsbc.co.uk", "lloydsbank.co.uk", "lloydsbank.com",
		"natwest.com", "rbs.co.uk", "santander.co.uk", "halifax.co.uk",
		"halifax-online.co.uk", "nationwide.co.uk", "tsb.co.uk", "firstdirect.com",
		"metrobankonline.co.uk", "monzo.com", "starlingbank.com", "aib.ie",
		"bankofireland.com", "ptsb.ie",
	}},
	{"United States", []string{
		"chase.com", "bankofamerica.com", "wellsfargo.com", "citi.com", "citibank.com",
		"usbank.com", "pnc.com", "capitalone.com", "truist.com", "schwab.com",
		"ally.com", "discover.com", "americanexpress.com", "navyfederal.org", "usaa.com",
		"fidelity.com", "vanguard.com",
	}},
	{"Canada", []string{
		"rbc.com", "rbcroyalbank.com", "td.com", "scotiabank.com", "bmo.com", "cibc.com",
		"tangerine.ca", "desjardins.com",
	}},
	{"Europe", []string{
		"ing.com", "ing.nl", "ing.de", "abnamro.nl", "rabobank.nl", "deutsche-bank.de",
		"commerzbank.de", "sparkasse.de", "dkb.de", "n26.com", "societegenerale.fr",
		"credit-agricole.fr", "lcl.fr", "bancosantander.es", "bbva.es", "caixabank.es",
		"intesasanpaolo.com", "unicredit.it", "ubs.com", "postfinance.ch", "nordea.com",
		"nordea.se", "nordea.fi", "nordea.dk", "nordea.no", "danskebank.dk",
		"danskebank.com", "dnb.no", "seb.se", "swedbank.se", "handelsbanken.se",
	}},
	{"Asia", []string{
		"dbs.com", "dbs.com.sg", "ocbc.com", "uob.com.sg", "hsbc.com", "hsbc.com.hk",
		"sc.com", "icicibank.com", "hdfcbank.com", "onlinesbi.sbi", "axisbank.com",
		"kotak.com", "mufg.jp", "smbc.co.jp", "mizuhobank.co.jp", "bochk.com",
		"maybank2u.com.my", "cimbclicks.com.my", "bdo.com.ph", "bpi.com.ph",
	}},
	{"Africa, South America and the Middle East", []string{
		"fnb.co.za", "standardbank.co.za", "absa.co.za", "nedbank.co.za",
		"capitecbank.co.za", "itau.com.br", "bradesco.com.br", "bb.com.br",
		"nubank.com.br", "santander.com.br", "emiratesnbd.com", "adcb.com",
	}},
	{"Money apps", []string{
		"paypal.com", "wise.com", "revolut.com",
	}},
}

// defaultBankDomains is every default bank's domain.
func defaultBankDomains() []string {
	var all []string
	for _, r := range defaultBanks {
		all = append(all, r.Domains...)
	}
	return all
}
