package gtpu

import (
	"errors"
	"fmt"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

const fifoQdisc = "pfifo_fast"

type qdiscPlan int

const (
	qdiscKeep qdiscPlan = iota
	qdiscReplaceLeaves
	qdiscRebuild
)

func planFIFOQdisc(qdiscs []netlink.Qdisc, physical bool) (qdiscPlan, uint32) {
	var root netlink.Qdisc

	for _, q := range qdiscs {
		if q.Attrs().Parent == netlink.HANDLE_ROOT {
			root = q
		}
	}

	if root == nil {
		return qdiscRebuild, 0
	}

	switch root.Type() {
	case "noqueue":
		if physical {
			return qdiscRebuild, 0
		}

		return qdiscKeep, 0
	case fifoQdisc:
		return qdiscKeep, 0
	case "mq":
	default:
		return qdiscRebuild, 0
	}

	handle := root.Attrs().Handle
	if handle == 0 {
		return qdiscRebuild, 0
	}

	if len(nonFIFOLeaves(qdiscs, handle)) > 0 {
		return qdiscReplaceLeaves, handle
	}

	return qdiscKeep, handle
}

func setFIFOQdisc(l netlink.Link) (string, error) {
	physical := l.Type() == "device"

	qdiscs, err := listQdiscs(l)
	if err != nil {
		return "", err
	}

	plan, handle := planFIFOQdisc(qdiscs, physical)

	switch plan {
	case qdiscKeep:
		return "", nil
	case qdiscReplaceLeaves:
		if err := replaceMQLeaves(l, handle); err != nil {
			return "", err
		}

		return "mq with " + fifoQdisc + " leaves", nil
	}

	index := l.Attrs().Index

	if err := replaceQdisc(index, netlink.HANDLE_ROOT, "noqueue"); err != nil {
		return "", err
	}

	if err := replaceQdisc(index, netlink.HANDLE_ROOT, "mq"); err != nil {
		if !errors.Is(err, unix.EOPNOTSUPP) {
			return "", err
		}

		if err := replaceQdisc(index, netlink.HANDLE_ROOT, fifoQdisc); err != nil {
			return "", err
		}

		return fifoQdisc, nil
	}

	qdiscs, err = listQdiscs(l)
	if err != nil {
		return "", err
	}

	if _, handle = planFIFOQdisc(qdiscs, physical); handle == 0 {
		return "", fmt.Errorf("root mq qdisc not found after creating it")
	}

	if err := replaceMQLeaves(l, handle); err != nil {
		return "", err
	}

	return "mq with " + fifoQdisc + " leaves", nil
}

func replaceMQLeaves(l netlink.Link, handle uint32) error {
	qdiscs, err := listQdiscs(l)
	if err != nil {
		return err
	}

	for _, parent := range nonFIFOLeaves(qdiscs, handle) {
		if err := replaceQdisc(l.Attrs().Index, parent, fifoQdisc); err != nil {
			return err
		}
	}

	return nil
}

func nonFIFOLeaves(qdiscs []netlink.Qdisc, handle uint32) []uint32 {
	major, _ := netlink.MajorMinor(handle)

	var parents []uint32

	for _, q := range qdiscs {
		parent := q.Attrs().Parent
		parentMajor, _ := netlink.MajorMinor(parent)

		if parent != netlink.HANDLE_ROOT && parent != netlink.HANDLE_CLSACT && parentMajor == major && q.Type() != fifoQdisc {
			parents = append(parents, parent)
		}
	}

	return parents
}

func listQdiscs(l netlink.Link) ([]netlink.Qdisc, error) {
	var err error

	for range 5 {
		var qdiscs []netlink.Qdisc

		qdiscs, err = netlink.QdiscList(l)
		if err == nil {
			return qdiscs, nil
		}

		if !errors.Is(err, netlink.ErrDumpInterrupted) {
			break
		}
	}

	return nil, fmt.Errorf("list qdiscs: %w", err)
}

func replaceQdisc(index int, parent uint32, kind string) error {
	err := netlink.QdiscReplace(&netlink.GenericQdisc{
		QdiscAttrs: netlink.QdiscAttrs{LinkIndex: index, Parent: parent},
		QdiscType:  kind,
	})
	if err != nil {
		return fmt.Errorf("replace qdisc %s at parent %x: %w", kind, parent, err)
	}

	return nil
}
