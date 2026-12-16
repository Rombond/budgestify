package portfolio

import (
	"context"
	"errors"
	"fmt"

	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/money"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// Contribution room statuses.
const (
	RoomUnset = "unset" // no limit entered for the year
	RoomOK    = "ok"    // room left
	RoomFull  = "full"  // used exactly
	RoomOver  = "over"  // contributions exceed the limit
)

// RoomSubtypes are the registered Account kinds that have Contribution room.
var RoomSubtypes = []ledger.InvestmentSubtype{ledger.TFSA, ledger.RRSP, ledger.FHSA}

// RoomStatus is a User's Contribution room for one Account kind and year. Limit is entered by hand; Used is
// the sum of the year's contributions to the User's own personal Accounts of that kind, converted into Limit's
// currency at each contribution's date (the User's default currency while there is no limit). Contributions
// with no exchange rate are not counted and make Unconverted > 0. Remaining is Limit - Used (negative when over).
type RoomStatus struct {
	Subtype     ledger.InvestmentSubtype
	Year        int
	Limit       *money.Amount
	Used        money.Amount
	Remaining   *money.Amount
	Status      string
	Unconverted int
}

func roomYear(year int) bool { return year >= 1900 && year <= 2200 }

func roomSubtype(st ledger.InvestmentSubtype) bool {
	for _, x := range RoomSubtypes {
		if x == st {
			return true
		}
	}
	return false
}

// ContributionRoom is the status of every Account kind with Contribution room for a year, TFSA, RRSP, FHSA.
func (s *Service) ContributionRoom(ctx context.Context, actor string, year int) ([]RoomStatus, error) {
	if !roomYear(year) {
		return nil, invalid("year")
	}
	l := s.st.LedgerRead()
	out := make([]RoomStatus, 0, len(RoomSubtypes))
	for _, st := range RoomSubtypes {
		r, err := s.roomStatus(ctx, l, actor, st, year)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Service) roomStatus(ctx context.Context, l store.Ledger, user string, st ledger.InvestmentSubtype, year int) (RoomStatus, error) {
	rs := RoomStatus{Subtype: st, Year: year, Status: RoomUnset}
	cur := ""
	limit, err := l.Room(ctx, user, string(st), year)
	switch {
	case err == nil:
		cur = limit.Currency
		a, _ := money.New(limit.LimitMinor, cur)
		rs.Limit = &a
	case errors.Is(err, store.ErrNotFound):
		if cur, err = defaultCurrency(ctx, l, user); err != nil {
			return rs, err
		}
	default:
		return rs, err
	}
	rs.Used = zero(cur)
	// contributions to archived or deleted Accounts still used the room
	ops, err := l.ContributionOperations(ctx, user, string(st), yearStart(year), yearEnd(year))
	if err != nil {
		return rs, err
	}
	conv := newConverter(ctx, l, "", cur, s.utcToday())
	for _, o := range ops {
		amt, _ := money.New(o.AmountMinor, o.Currency)
		c, ok, err := conv.convert(amt, o.Date)
		if err != nil {
			return rs, err
		}
		if !ok {
			rs.Unconverted++
			continue
		}
		if rs.Used, err = rs.Used.Add(c); err != nil {
			return rs, wrapMoney(err)
		}
	}
	if rs.Limit != nil {
		rem, err := rs.Limit.Sub(rs.Used)
		if err != nil {
			return rs, wrapMoney(err)
		}
		rs.Remaining = &rem
		switch {
		case rem.Minor() > 0:
			rs.Status = RoomOK
		case rem.Minor() == 0:
			rs.Status = RoomFull
		default:
			rs.Status = RoomOver
		}
	}
	return rs, nil
}

func yearStart(y int) string { return fmt.Sprintf("%04d-01-01", y) }
func yearEnd(y int) string   { return fmt.Sprintf("%04d-12-31", y) }

// SetContributionRoom sets the yearly limit of an Account kind (entered by hand, not negative) and returns the
// new status.
func (s *Service) SetContributionRoom(ctx context.Context, actor string, st ledger.InvestmentSubtype, year int, limit money.Amount) (RoomStatus, error) {
	switch {
	case !roomSubtype(st):
		return RoomStatus{}, invalid("subtype: tfsa, rrsp or fhsa")
	case !roomYear(year):
		return RoomStatus{}, invalid("year")
	case limit.Minor() < 0:
		return RoomStatus{}, invalid("limit: not negative")
	}
	err := s.st.LedgerWrite(ctx, func(l store.Ledger) error {
		return l.PutRoom(ctx, store.RoomRow{UserID: actor, Subtype: string(st), Year: year, LimitMinor: limit.Minor(),
			Currency: limit.Currency().Code(), UpdatedAt: s.now().Unix()})
	})
	if err != nil {
		return RoomStatus{}, err
	}
	return s.roomStatus(ctx, s.st.LedgerRead(), actor, st, year)
}
