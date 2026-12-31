"""Build-only Go overlay for owner daemons. Never edit the upstream checkout."""
import argparse
import json
import mmap
from pathlib import Path


NOTICE = 'Owner firmware: manual SSH updates only'


def verify(daemon: Path):
    """Catch a missing overlay at packaging. Not a replacement for the qualified digest."""
    with daemon.open('rb') as stream, mmap.mmap(stream.fileno(), 0, access=mmap.ACCESS_READ) as data:
        if data.find(NOTICE.encode()) < 0 or any(data.find(s) >= 0 for s in (
            b'checking for an update failed', b'installing an update by itself, overnight',
            b'update_outcome', b'this build\'s version is not one Home Assistant can rank',
        )):
            raise ValueError(f'{daemon}: expected manual-only owner firmware')


def overlay(source: Path, output: Path):
    """Apply only to the prepared daemon. Fail closed on a changed patch site."""
    feature = source.resolve() / 'internal/feature'
    output = output.resolve()
    replacements = {}

    def change(name, *edits):
        original = feature / name
        text = original.read_text()
        for old, new in edits:
            if isinstance(old, tuple):
                begin, end = old
                if text.count(begin) != 1 or text.count(end) != 1:
                    raise ValueError(f'{original}: unexpected update UI')
                old = text[text.index(begin):text.index(end, text.index(begin))]
            if text.count(old) != 1:
                raise ValueError(f'{original}: unexpected owner update policy context: {old}')
            text = text.replace(old, new)
        target = output / name
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(text)
        replacements[str(original)] = str(target)

    # Keep the component's boot-trial settlement, but never construct the HA
    # update entities, subscribe to HA connects, or consult a release channel.
    # Compile-time gates also protect direct callers (screen, first run, web).
    def gate(signature, result=''):
        start = 'func (u *Firmware) ' + signature + ' {'
        return start, start + '\n\tif manualOnly { return' + result + ' }\n'

    change('firmware/firmware.go',
           ('func build() *Firmware {', f'''const manualOnly = true

func build() *Firmware {{
	if manualOnly {{
		slog.Info("{NOTICE}")
		update.RolledBack()
		return &Firmware{{}}
	}}'''),
           gate('Entities() []esphome.Entity', ' nil'),
           gate('Offered() string', ' ""'),
           gate('CheckNow(ctx context.Context) error', f' errors.New("{NOTICE}")'),
           gate('Install(ctx context.Context)'),
           gate('SourceChanged()'),
           gate('SetChannel(label string)'))
    change('firmware/auto.go',
           gate('Restore(c config.Config)'), gate('SetAutoInstall(on bool)'),
           gate('AutoInstall() bool', ' false'))
    change('firmware/schedule.go',
           ('\tgo f.autoLoop(ctx)\n', ''),
           ('\t\tupdate.Commit()\n\t\tf.Check(ctx)', '\t\tupdate.Commit()'),
           ('''\tt := time.NewTicker(checkEvery)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			f.Check(ctx)
		}
	}''', '\t<-ctx.Done()\n\treturn nil'))

    # Skip the opt-in step, including a device paused there before the upgrade.
    change('firstrun/screen_dot.go', ('Home, Updates, Sound', 'Home, Sound'))
    change('firstrun/firstrun.go',
           ('Home, Updates, Sound', 'Home, Sound'),
           ('s := config.Get().FirstRun.Step', 's := config.Get().FirstRun.Step\n\tif s == Updates { return Sound }'))
    change('display/sheet.go',
           (('\tfw := firmware.Get()\n\tupdates :=', '\trestart := settingRow{id: "restart"'), ''),
           ('\t\tupdates,\n', '\t\tsettingRow{label: fmt.Sprintf(tr("this_version"), st.version), kind: ctlValue},\n'))
    change('setup/status.go',
           ('running+` `+tr("web_status_software_nothing_newer")', 'running'))
    change('setup/updates.go',
           ('func updatesSection(w http.ResponseWriter, token string) {',
            'const manualOnly = true\n\nfunc updatesSection(w http.ResponseWriter, token string) {\n\tif manualOnly { return }'),
           ('func saveUpdates(what string, auto bool) string {',
            f'func saveUpdates(what string, auto bool) string {{\n\tif manualOnly {{ return "{NOTICE}" }}'),
           ('func saveUpdateSource(typed string) string {',
            f'func saveUpdateSource(typed string) string {{\n\tif manualOnly {{ return "{NOTICE}" }}'))
    manifest = output / 'overlay.json'
    manifest.write_text(json.dumps({'Replace': replacements}))
    return manifest


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    actions = parser.add_subparsers(dest='action', required=True)
    build = actions.add_parser('overlay')
    build.add_argument('source', type=Path)
    build.add_argument('output', type=Path)
    actions.add_parser('verify').add_argument('daemon', type=Path)
    args = parser.parse_args()
    if args.action == 'overlay':
        overlay(args.source, args.output)
    else:
        verify(args.daemon)
