package taskqueue

import "fmt"

// PeriodicTaskTag tags a constructor that returns one periodic task for
// queue; a tag naming another queue leaves it unscheduled with no error.
func PeriodicTaskTag(queue string) string { return groupTag(periodicTaskGroup(queue), false) }

// PeriodicTasksTag tags a constructor that returns periodic tasks for queue as a slice.
func PeriodicTasksTag(queue string) string { return groupTag(periodicTaskGroup(queue), true) }

func periodicTaskGroup(queue string) string { return "taskqueue.periodic_tasks." + queue }

func groupTag(group string, flatten bool) string {
	if flatten {
		group += ",flatten"
	}
	return fmt.Sprintf("group:%q", group)
}

// LaneTag names queue's enqueuer, schema registry and handler registrar, for
// a business module that uses more than the one lane Bind selects.
func LaneTag(queue string) string { return fmt.Sprintf(`name:%q`, queue) }
