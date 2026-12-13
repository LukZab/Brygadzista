package core

import "time"

// Bucket — dni robocze w jednym tygodniu lub miesiącu (Start = pierwszy dzień okresu, RRRR-MM-DD).
type Bucket struct {
	Start  string `json:"start"`
	P1     int    `json:"p1"`
	P2     int    `json:"p2"`
	Joint  int    `json:"joint"`  // dni na budowach wspólnych (wliczone w P1/P2)
	Wpisow int    `json:"wpisow"` // liczba wpisów
}

// KindShare — liczba wpisów według rodzaju: razem / sam (jedna osoba dla drugiej) / solo / wspólna budowa.
type KindShare struct {
	Together int `json:"together"`
	Alone    int `json:"alone"`
	Solo     int `json:"solo"`
	Joint    int `json:"joint"`
}

// BalancePoint — bilans po ostatnim wpisie danego dnia.
type BalancePoint struct {
	Date    string `json:"date"`
	Balance int    `json:"balance"`
}

// Charts — dane do wykresów w panelu.
type Charts struct {
	Bucket  string         `json:"bucket"` // "week" albo "month"
	Buckets []Bucket       `json:"buckets"`
	Kinds   KindShare      `json:"kinds"`
	Balance []BalancePoint `json:"balance"`
}

// bucketStart zwraca początek tygodnia (poniedziałek) albo miesiąca dla daty RRRR-MM-DD.
func bucketStart(date, bucket string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	if bucket == "month" {
		return t.Format("2006-01") + "-01"
	}
	off := (int(t.Weekday()) + 6) % 7
	return t.AddDate(0, 0, -off).Format("2006-01-02")
}

// BuildCharts liczy agregaty z wpisów od `from` do `to` (włącznie; puste = bez granicy).
// Słupki i rodzaje wpisów obejmują wpisy z budową (jak Stats); trend bilansu liczony od początku historii.
func BuildCharts(st *Instance, from, to, bucket string) Charts {
	if bucket != "month" {
		bucket = "week"
	}
	out := Charts{Bucket: bucket, Buckets: []Bucket{}, Balance: []BalancePoint{}}
	idx := map[string]int{}
	bal := st.InitialBalance
	for i := range st.Entries {
		e := &st.Entries[i]
		if e.Status == StatusCancelled {
			continue
		}
		if e.Type == TypeSettlement {
			bal = 0
		} else {
			bal += e.Delta
		}
		if (from == "" || e.Date >= from) && (to == "" || e.Date <= to) && e.Status != StatusAuto {
			if n := len(out.Balance); n > 0 && out.Balance[n-1].Date == e.Date {
				out.Balance[n-1].Balance = bal
			} else {
				out.Balance = append(out.Balance, BalancePoint{Date: e.Date, Balance: bal})
			}
		}
		if !CountsInStats(e) || (from != "" && e.Date < from) || (to != "" && e.Date > to) {
			continue
		}
		p1, p2 := EntryDays(st, e)
		k := bucketStart(e.Date, bucket)
		j, ok := idx[k]
		if !ok {
			j = len(out.Buckets)
			idx[k] = j
			out.Buckets = append(out.Buckets, Bucket{Start: k})
		}
		b := &out.Buckets[j]
		b.P1 += p1
		b.P2 += p2
		b.Wpisow++
		switch e.Type {
		case TypeTogether:
			out.Kinds.Together++
		case TypeAlone:
			out.Kinds.Alone++
		case TypeJoint:
			out.Kinds.Joint++
			b.Joint += p1 + p2
		default:
			out.Kinds.Solo++
		}
	}
	// wpisy bywają dopisywane wstecz — słupki w kolejności dat
	for i := 1; i < len(out.Buckets); i++ {
		for j := i; j > 0 && out.Buckets[j].Start < out.Buckets[j-1].Start; j-- {
			out.Buckets[j], out.Buckets[j-1] = out.Buckets[j-1], out.Buckets[j]
		}
	}
	return out
}
