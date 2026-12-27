package offlinemonitor

import (
	"context"
	"testing"
	"time"

	"healthbeat-server/internal/alertengine"
	"healthbeat-server/internal/notify"
	"healthbeat-server/internal/testdb"
)

// Server'ın kendi kesintisi host'ları çevrimdışı göstermez: süre, server'ın açılışından (ya da veritabanına yeniden
// ulaşmasından) sonra da dolmalıdır. Gerçekten susan host yine bulunur.
func TestServerDowntimeIsNotBlamedOnHosts(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	engine := alertengine.New(pool, notify.Static{notify.EmailChannel{Mailer: notify.New(notify.Config{})}}, "")
	t.Cleanup(engine.Flush)
	host := testdb.PushHost(t, pool, testdb.Org(t, pool, "o"), "h", "") // interval 10 sn: 30 sn sonra çevrimdışı
	if _, err := pool.Exec(ctx, `UPDATE host_status SET status = 'online', last_seen = now() - interval '5 minutes' WHERE host_id = $1`, host); err != nil {
		t.Fatal(err)
	}
	offlineAlerts := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM alerts WHERE host_id = $1 AND alert_type = 'host_offline'`, host).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	m := New(pool, engine)
	m.check(ctx)
	if n := offlineAlerts(); n != 0 {
		t.Fatalf("%d offline alert(s) right after a restart, want 0", n)
	}

	// Veritabanına ulaşılamayan bir denetim süreyi baştan başlatır.
	m.watchingSince = time.Now().Add(-time.Minute)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	m.check(canceled)
	m.check(ctx)
	if n := offlineAlerts(); n != 0 {
		t.Fatalf("%d offline alert(s) right after a database outage, want 0", n)
	}

	m.watchingSince = time.Now().Add(-31 * time.Second)
	m.check(ctx)
	if n := offlineAlerts(); n != 1 {
		t.Fatalf("%d offline alert(s) once the host's own time is up, want 1", n)
	}
}
