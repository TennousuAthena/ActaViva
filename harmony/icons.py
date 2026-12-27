"""Render the desktop Reicon outlines as monochrome ArkUI resources."""
import pathlib
import re
import sys

root = pathlib.Path(sys.argv[1])
for name in ('Microphone', 'DocumentUpload', 'Soundwave', 'CheckCircle', 'Setting',
             'ArrowLeft', 'Folder', 'Play', 'Pause', 'DocumentDownload', 'Add'):
    source = pathlib.Path('node_modules/reicon-preact/icons', name + '.js').read_text()
    outline = re.search(r'O: `([^`]+)`', source).group(1)
    for mode, ink, page in [('base', '#181818', '#FFFFFF'), ('dark', '#F3F3F3', '#181818')]:
        output = root / mode / 'media'
        output.mkdir(parents=True, exist_ok=True)
        for variant, color in [('', ink), ('_inverse', page)] if name == 'Microphone' else [('', ink)]:
            (output / ('ic_' + name.lower() + variant + '.svg')).write_text(
                '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none">'
                + outline.replace('currentColor', color) + '</svg>\n')
