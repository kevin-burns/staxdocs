import signal
import sys

from .cli import main

# SIGTERM ends a run like Ctrl-C: exit 130 with an "interrupted" event, crawl left resumable.
signal.signal(signal.SIGTERM, signal.default_int_handler)
sys.exit(main())
