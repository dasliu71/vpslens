package main

import "log"

func v65LogBudgetWarning(used uint64) {
	log.Printf("Full-check bidirectional interface threshold reached: %d bytes; stop reserve remains active", used)
}
