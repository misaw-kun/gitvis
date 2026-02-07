package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"
)

type CommitEvent struct {
	Timestamp string
}

type Week [7]int

func readGitLog(author string, since string, until string, repoPath string, lines chan<- string) {
	args := []string{"-C", repoPath, "log"}
	// exec git log
	if author != "" {
		args = append(args, "--author="+author)
	}
	if since != "" {
		args = append(args, "--since="+since)
	}
	if until != "" {
		args = append(args, "--until="+until)
	}
	cmd := exec.Command("git", args...)
	// getting the output pipe
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		log.Fatal(err)
	}
	defer stdout.Close()

	// starting the process
	if err := cmd.Start(); err != nil {
		log.Fatal(err)
	}

	// reading output with a scanner -> sending over 'lines' channel
	scanner := bufio.NewScanner(stdout)

	defer close(lines)
	for scanner.Scan() {
		line := scanner.Text()
		lines <- line
	}

	if err := scanner.Err(); err != nil {
		log.Fatal(err)
	}

	// wait for completion (free up)
	if err := cmd.Wait(); err != nil {
		log.Fatal(err)
	}
}

func parseCommits(lines <-chan string, events chan<- CommitEvent) {
	defer close(events)
	for line := range lines {
		if rest, ok := strings.CutPrefix(line, "Date:"); ok {
			dateStr := strings.TrimSpace(rest)
			events <- CommitEvent{Timestamp: dateStr}
		}
	}
}

func aggregateByDay(events <-chan CommitEvent) map[string]int {
	commitsPerDay := make(map[string]int)
	for event := range events {
		date, err := time.Parse("Mon Jan 2 15:04:05 2006 -0700", event.Timestamp)
		if err != nil {
			log.Fatal(err)
		}
		key := date.Format(time.DateOnly)

		commitsPerDay[key]++
	}
	return commitsPerDay
}

func buildGrid(commitsPerDay map[string]int, weeks int) ([]Week, time.Time) {
	//floor the time to start of day
	now := time.Now().Truncate(24 * time.Hour)
	currentSunday := now.AddDate(0, 0, -int(now.Weekday()))
	firstSunday := currentSunday.AddDate(0, 0, -(weeks-1)*7)
	grid := make([]Week, weeks)

	for w := range weeks {
		for d := range 7 {
			//find specific date for cell at this position
			date := firstSunday.AddDate(0, 0, (w*7)+d)
			key := date.Format(time.DateOnly)

			// if date is in future, ignore
			if date.After(now) {
				grid[w][d] = 0
				continue
			}
			grid[w][d] = commitsPerDay[key]
		}
	}
	return grid, firstSunday
}

func printMonthLabels(firstSunday time.Time, weeks int) {
	prevMonth := time.Month(0)
	fmt.Print("")

	for w := range weeks {
		weekStart := firstSunday.AddDate(0, 0, w*7)
		m := weekStart.Month()

		if m != prevMonth {
			fmt.Printf("%s ", m.String()[:3])
			prevMonth = m
		} else {
			fmt.Print("  ")
		}
	}
	fmt.Println()
}

func printGrid(grid []Week, useColor bool) {
	levels := []rune{'·', '░', '▒', '▓', '█'}
	var greenColors = []int{0, 22, 28, 34, 40}
	var weekdays = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	max := 0

	// finding highest number of commit, global maximum
	for _, week := range grid {
		for _, c := range week {
			if c > max {
				max = c
			}
		}
	}

	for d := range 7 {
		fmt.Printf("%-3s ", weekdays[d])
		for w := range len(grid) {
			c := grid[w][d]
			var ch rune
			var intensity int
			//compute a bucket index
			if c == 0 || max == 0 {
				ch = levels[0]
			} else {
				intensity = c * (len(levels) - 1) / max
				ch = levels[intensity]
			}

			if useColor && intensity > 0 {
				fmt.Printf("\033[38;5;%dm%c\033[0m ", greenColors[intensity], ch)
			} else {
				fmt.Printf("%c ", ch)
			}
		}
		fmt.Println()
	}
}

func ensureGitRepo(path string) {
	cmd := exec.Command("git", "-C", path, "rev-parse", "--is-inside-work-tree")
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "true" {
		log.Fatalf(
			"error: %s is not a git repo\nhint: run gitvis inside a repo or pass --path <repo>",
			path,
		)
	}
}

func main() {
	//this is deliberate, only for prod
	log.SetFlags(0)
	//flags
	repoPath := flag.String("path", ".", "Path to git repo")
	weeks := flag.Int("weeks", 52, "Number of weeks to display")
	noColor := flag.Bool("no-color", false, "Disable ANSI colors")
	author := flag.String("author", "", "Filter commits by author")
	since := flag.String("since", "", "Show")
	until := flag.String("until", "", "Show commits before this date (YYYY-MM-DD)")
	flag.Parse()

	if _, err := os.Stat(*repoPath); err != nil {
		log.Fatalf("error: path does not exist: %s", *repoPath)
	}

	ensureGitRepo(*repoPath)
	lines := make(chan string)
	events := make(chan CommitEvent)
	//firing producer (log reader)
	go readGitLog(*author, *since, *until, *repoPath, lines)
	//firing parser (log transform)
	go parseCommits(lines, events)

	commitsPerDay := aggregateByDay(events)

	grid, firstSunday := buildGrid(commitsPerDay, *weeks)
	printMonthLabels(firstSunday, *weeks)
	printGrid(grid, !*noColor)
}
