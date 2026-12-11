use std::time::Duration;

const FIRST_WAIT: u64 = 1;
const MAX_WAIT: u64 = 60;
const STABLE: Duration = Duration::from_secs(60);
const FAILED_STARTS_BEFORE_WINDOW: u32 = 3;

// When reefd starts again. It never gives up: the owner's routines depend on it running.
#[derive(Default)]
pub struct Backoff {
    failed: u32,
}

impl Backoff {
    // reefd died after `up`; returns how long to wait before starting it again. A reefd that stayed
    // up for a minute was working, so its death starts the wait over.
    pub fn failed(&mut self, up: Duration) -> Duration {
        if up >= STABLE {
            self.failed = 0;
        }
        self.failed = self.failed.saturating_add(1);
        let wait = FIRST_WAIT.saturating_mul(2u64.saturating_pow(self.failed - 1));
        Duration::from_secs(wait.min(MAX_WAIT))
    }

    pub fn show_window(&self) -> bool {
        self.failed >= FAILED_STARTS_BEFORE_WINDOW
    }

    pub fn reset(&mut self) {
        self.failed = 0;
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const QUICK: Duration = Duration::from_secs(1);

    #[test]
    fn waits_double_to_a_minute_and_never_give_up() {
        let mut backoff = Backoff::default();
        let waits: Vec<u64> = (0..10).map(|_| backoff.failed(QUICK).as_secs()).collect();
        assert_eq!(waits, [1, 2, 4, 8, 16, 32, 60, 60, 60, 60]);
        for _ in 0..1000 {
            assert_eq!(backoff.failed(QUICK), Duration::from_secs(60));
        }
    }

    #[test]
    fn reefd_up_for_a_minute_resets_the_wait() {
        let mut backoff = Backoff::default();
        for _ in 0..5 {
            backoff.failed(QUICK);
        }
        assert_eq!(backoff.failed(Duration::from_secs(59)).as_secs(), 32);
        assert_eq!(backoff.failed(Duration::from_secs(60)).as_secs(), 1);
        assert_eq!(backoff.failed(QUICK).as_secs(), 2);
    }

    #[test]
    fn window_shows_after_three_failed_starts() {
        let mut backoff = Backoff::default();
        assert!(!backoff.show_window());
        backoff.failed(QUICK);
        backoff.failed(QUICK);
        assert!(!backoff.show_window());
        backoff.failed(QUICK);
        assert!(backoff.show_window());
    }

    #[test]
    fn try_now_starts_the_wait_over() {
        let mut backoff = Backoff::default();
        for _ in 0..8 {
            backoff.failed(QUICK);
        }
        backoff.reset();
        assert!(!backoff.show_window());
        assert_eq!(backoff.failed(QUICK).as_secs(), 1);
    }
}
