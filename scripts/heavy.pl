# Run by `heavy` (scripts/heavylock): heavy.pl <lock> <owner pid> <command...>.
# Runs the command in a process group of its own, records that group in the lock, and stops the group
# if the owner (the suite's shell) disappears without a trap, e.g. its whole group got SIGKILL.
use strict;
use warnings;
use POSIX qw(:signal_h WNOHANG _exit);

my ($lock, $owner) = splice @ARGV, 0, 2;
my $old = POSIX::SigSet->new;
sigprocmask(SIG_BLOCK, POSIX::SigSet->new(SIGINT, SIGQUIT, SIGTERM), $old);
setpgrp(0, 0);

# A SIGTERM on the owner may already be freeing the lock: run only if the lock is still the owner's
# and not being freed, else the command would run with no lock. heavyfree makes `stop` before it reads
# the recorded groups, so it either sees this group or this check sees `stop`.
my $rec = "$lock/g.$$";
sub recorded {
	open(my $f, '>', $rec) or return 0;
	close $f;
	open(my $o, '<', "$lock/owner") or return 0;
	return ((split ' ', <$o> // '')[0] // '') eq $owner && !-e "$lock/stop" && kill(0, $owner);
}
unless (recorded()) {
	unlink $rec;
	print STDERR "heavy: the lock is gone, not running $ARGV[0]\n";
	_exit(1);
}

$SIG{INT} = $SIG{QUIT} = $SIG{TERM} = 'IGNORE';
defined(my $pid = fork) or _exit(1);
if (!$pid) {
	# A background job of a non-interactive shell starts with INT and QUIT ignored.
	$SIG{INT} = $SIG{QUIT} = $SIG{TERM} = 'DEFAULT';
	# A TERM that heavyfree sent while TERM was ignored is gone; `stop` says it was sent.
	_exit(143) if -e "$lock/stop";
	sigprocmask(SIG_SETMASK, $old);
	no warnings 'exec';
	exec { $ARGV[0] } @ARGV or print STDERR "heavy: cannot run $ARGV[0]: $!\n";
	_exit(127);
}
sigprocmask(SIG_SETMASK, $old);

# With the owner gone nobody else stops the group, so go on until only this process is left in it.
# Linux pgrep lists this process; BSD/macOS pgrep leaves out its own ancestors, so it does not.
sub alone { my @p = grep { $_ != $$ } `pgrep -g $$`; return !@p }
my ($st, $kill_at);
while (1) {
	$st = $? if !defined $st && waitpid($pid, WNOHANG) == $pid;
	my $gone = !kill 0, $owner;
	last if defined $st && (!$gone || alone());
	if ($gone) {
		if (!defined $kill_at) { $kill_at = time + 20; kill 'TERM', -$$ }
		elsif (time >= $kill_at) { kill 'KILL', -$$ }
	}
	select undef, undef, undef, 0.25;
}
exit(($st & 127) ? 128 + ($st & 127) : $st >> 8);
