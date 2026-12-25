package gateway

const (
	telnetIAC  = byte(255)
	telnetWILL = byte(251)
	telnetWONT = byte(252)
	telnetDO   = byte(253)
	telnetDONT = byte(254)
	telnetSB   = byte(250)
	telnetSE   = byte(240)
)

const (
	telnetStateData = iota
	telnetStateIAC
	telnetStateSkipOption
	telnetStateSubnegotiation
	telnetStateSubnegotiationIAC
)

type TelnetFilter struct {
	state        int
	optionVerb   byte
	PrivateInput bool
	privateData  bool // This read contained bytes while server echo was enabled.
}

func (f *TelnetFilter) Filter(data []byte) []byte {
	f.privateData = false
	if len(data) == 0 {
		return nil
	}

	out := make([]byte, 0, len(data))
	for _, b := range data {
		switch f.state {
		case telnetStateData:
			if b == telnetIAC {
				f.state = telnetStateIAC
				continue
			}
			out = append(out, b)
		case telnetStateIAC:
			switch b {
			case telnetWILL, telnetWONT, telnetDO, telnetDONT:
				f.optionVerb = b
				f.state = telnetStateSkipOption
			case telnetSB:
				f.state = telnetStateSubnegotiation
			case telnetIAC:
				out = append(out, b)
				f.state = telnetStateData
			default:
				// Some SMAUG output has a raw CP1251 я (0xff) instead of IAC IAC.
				// Keep both bytes if the second one cannot be a classic Telnet command or EOR.
				if b < 239 {
					out = append(out, telnetIAC, b)
				}
				f.state = telnetStateData
			}
		case telnetStateSkipOption:
			if b == 1 && (f.optionVerb == telnetWILL || f.optionVerb == telnetWONT) {
				if f.PrivateInput && len(out) > 0 {
					f.privateData = true
				}
				f.PrivateInput = f.optionVerb == telnetWILL
			}
			f.state = telnetStateData
		case telnetStateSubnegotiation:
			if b == telnetIAC {
				f.state = telnetStateSubnegotiationIAC
			}
		case telnetStateSubnegotiationIAC:
			if b == telnetSE {
				f.state = telnetStateData
				continue
			}
			if b != telnetIAC {
				f.state = telnetStateSubnegotiation
			}
		}
	}

	return out
}
