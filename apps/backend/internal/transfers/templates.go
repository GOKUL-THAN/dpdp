package transfers

import "time"

func RuleTemplates() []RuleTemplate {
	return []RuleTemplate{
		{
			Code: "gdpr-chapter-v", JurisdictionCode: "EU", AppliesTo: "source",
			Name:              "GDPR Chapter V international transfers",
			LegalCitation:     "Regulation (EU) 2016/679, Articles 44-49; Commission Implementing Decision (EU) 2021/914",
			OfficialSourceURL: "https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng",
			EffectiveFrom:     time.Date(2018, time.May, 25, 0, 0, 0, 0, time.UTC),
			Requirements: []Requirement{
				{
					Code:        "transfer-mechanism",
					Description: "Record the applicable Chapter V mechanism. A destination or hosting location alone is not an adequacy decision; include the Commission decision and scope, or the safeguard and transfer-impact evidence, as applicable.",
					Alternatives: [][]string{
						{"adequacy_assessment", "adequacy_decision"},
						{"standard_contractual_clauses", "transfer_impact_assessment", "contractual_safeguards"},
						{"other"},
					},
				},
				{
					Code:         "purpose-and-necessity",
					Description:  "Record the purpose, necessity, recipient, and transfer minimisation assessment supporting the transfer.",
					Alternatives: [][]string{{"other"}},
				},
			},
		},
		{
			Code: "china-cross-border-data-flows", JurisdictionCode: "CN", AppliesTo: "source",
			Name:              "China personal information export assessment",
			LegalCitation:     "CAC Order No. 16, Provisions on Promoting and Regulating Cross-Border Data Flows, Articles 2-11 (effective 22 March 2024); Personal Information Protection Law, Articles 38-39 and 55",
			OfficialSourceURL: "https://www.cac.gov.cn/2024-03/22/c_1712776611775634.htm",
			EffectiveFrom:     time.Date(2024, time.March, 22, 0, 0, 0, 0, time.UTC),
			Requirements: []Requirement{
				{
					Code:         "cumulative-export-volume",
					Description:  "Evidence cumulative China-to-overseas export counts, classified as non-sensitive and sensitive personal information and measured from 1 January of the current year.",
					AppliesWhen:  "china_counting_period_required",
					Alternatives: [][]string{{"china_transfer_volume"}},
				},
				{
					Code:         "security-assessment",
					Description:  "CAC data-export security assessment evidence is required for a critical information infrastructure operator, important data, at least 1,000,000 non-sensitive personal-information subjects, or at least 10,000 sensitive-personal-information subjects, unless a legally applicable exception is established.",
					AppliesWhen:  "china_security_assessment_required",
					Alternatives: [][]string{{"china_security_assessment"}},
				},
				{
					Code:         "standard-contract-or-certification",
					Description:  "For an applicable non-exempt export of at least 100,000 but fewer than 1,000,000 non-sensitive subjects, or fewer than 10,000 sensitive-personal-information subjects, evidence the filed standard contract or completed personal-information protection certification route.",
					AppliesWhen:  "china_scc_or_certification_required",
					Alternatives: [][]string{{"china_scc_filing"}, {"china_certification"}},
				},
				{
					Code:         "exemption-assessment",
					Description:  "Document and obtain legal review of any claimed exemption, including the applicable statutory facts and supporting records. The under-100,000 non-sensitive-subject threshold is available only to a processor that is not a critical information infrastructure operator and does not include sensitive personal information or important data.",
					AppliesWhen:  "china_exemption_assessment_required",
					Alternatives: [][]string{{"china_exemption_assessment"}},
				},
				{
					Code:         "personal-information-impact-assessment",
					Description:  "Record the personal information protection impact assessment and the applicable notice, separate-consent, and export safeguards.",
					Alternatives: [][]string{{"china_pipia"}},
				},
			},
		},
		{
			Code: "brazil-lgpd-international-transfer", JurisdictionCode: "BR", AppliesTo: "source",
			Name:              "Brazil LGPD international data transfers",
			LegalCitation:     "Law No. 13,709/2018 (LGPD), Articles 33-36; ANPD Resolution CD/ANPD No. 19 of 23 August 2024, Annex I, Articles 1-17, as corrected",
			OfficialSourceURL: "https://www.gov.br/anpd/pt-br/acesso-a-informacao/institucional/atos-normativos/regulamentacoes_anpd/resolucao-cd-anpd-no-19-de-23-de-agosto-de-2024",
			EffectiveFrom:     time.Date(2024, time.August, 23, 0, 0, 0, 0, time.UTC),
			Requirements: []Requirement{
				{
					Code:         "lgpd-legal-basis-and-purpose",
					Description:  "Document the applicable LGPD legal basis, legitimate and specific purpose, transparency, and data-minimisation assessment for the international transfer.",
					Alternatives: [][]string{{"other"}},
				},
				{
					Code:        "anpd-transfer-mechanism",
					Description: "Record a valid LGPD Article 33 transfer mechanism, such as a current ANPD adequacy decision, the ANPD standard contractual clauses incorporated without alteration, approved global corporate rules, specific contractual clauses, or another legally applicable Article 33 mechanism. Do not infer adequacy from geography.",
					Alternatives: [][]string{
						{"brazil_transfer_mechanism"},
						{"standard_contractual_clauses", "contractual_safeguards"},
					},
				},
				{
					Code:         "downstream-and-accountability",
					Description:  "Record recipient and onward-transfer controls and evidence that the controller and operator can demonstrate effective protection measures.",
					Alternatives: [][]string{{"other"}},
				},
			},
		},
	}
}
