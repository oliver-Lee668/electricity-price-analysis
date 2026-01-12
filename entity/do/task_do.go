package do

import (
	"encoding/xml"
)

type PublicationMarketDocument struct {
	XMLName      xml.Name   `xml:"Publication_MarketDocument"`
	TimeSeries   TimeSeries `xml:"TimeSeries"`
	TimeInterval struct {
		Start string `xml:"start"`
		End   string `xml:"end"`
	} `xml:"period>timeInterval"`
}

type TimeSeries struct {
	Period Period `xml:"Period"`
}

type Period struct {
	TimeInterval struct {
		Start string `xml:"start"`
		End   string `xml:"end"`
	} `xml:"timeInterval"`
	Points []Point `xml:"Point"`
}

type Point struct {
	Position int     `xml:"position"`
	Price    float64 `xml:"price.amount"`
}
