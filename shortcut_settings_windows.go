package main

import (
	"errors"
	"fmt"
)

type shortcutBindings struct {
	register   func(string, func()) error
	unregister func(string)
	actions    [shortcutCount]func()
	active     [shortcutCount]string
}

func (bindings *shortcutBindings) bind(keys [shortcutCount]string) error {
	var failures error
	for i, key := range keys {
		if key == "" || bindings.active[i] == key {
			continue
		}
		if err := bindings.register(key, bindings.actions[i]); err != nil {
			failures = errors.Join(failures, fmt.Errorf("「%s」的 %s 无法注册：%w", shortcutLabels[i], key, err))
		} else {
			bindings.active[i] = key
		}
	}
	return failures
}

func (bindings *shortcutBindings) unbind() [shortcutCount]string {
	prior := bindings.active
	for _, key := range prior {
		if key != "" {
			bindings.unregister(key)
		}
	}
	bindings.active = [shortcutCount]string{}
	return prior
}

func (bindings *shortcutBindings) replace(keys [shortcutCount]string) error {
	old := bindings.unbind()
	if err := bindings.bind(keys); err != nil {
		bindings.unbind()
		return errors.Join(err, bindings.bind(old))
	}
	return nil
}
