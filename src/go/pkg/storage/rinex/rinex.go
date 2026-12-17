// Package rinex writes GNSS observation epochs as RINEX observation files
// (WriteRinex), and turns gnss_observations rows back into epochs
// (ToEpochs). The RINEX encoding is gnsstools' (codecs/rinex). Layering: it
// imports earthscope and gnsstools, not convert or cmd.
package rinex
