package main

func init()                             { designSubs["status"] = runDesignStatus }
func runDesignStatus(args []string) int { return designReport(args, true) }
