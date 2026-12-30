"""Render the desktop Reicon outlines as monochrome ArkUI resources."""
import pathlib
import re
import sys

root = pathlib.Path(sys.argv[1])
for name in ('Microphone', 'Playlist', 'Soundwave', 'CheckCircle', 'InfoCircle', 'XCircle', 'Settings2',
             'ChatRoundDots', 'Checklist', 'ChevronDown', 'VolumeHigh', 'Globe', 'Github', 'History',
             'ShieldCheck', 'DocumentText', 'ArrowUpRight', 'Copy',
             'Cpu', 'BookOpen', 'Category', 'Plug', 'User', 'Laptop', 'Link', 'Subtitles', 'Sparkles', 'ChevronRight', 'Restart', 'More', 'Tag', 'ArrowLeft', 'Folder', 'Play', 'Pause', 'DocumentDownload', 'Add',
             'Users', 'Teacher', 'Note', 'Call', 'Microphone2', 'Film', 'Podcast', 'Headphones',
             'ChatRound', 'Pen', 'Briefcase', 'Bulb2', 'Code', 'Chart', 'Flag', 'Star', 'Heart', 'ChevronLeft', 'Hierarchy2',
             'Backward15Seconds', 'Forward15Seconds', 'Search', 'Filter', 'Minus', 'Maximize', 'ExitFullscreen', 'ChevronUp', 'X', 'Undo'):
    source = pathlib.Path('node_modules/reicon-preact/icons', name + '.js').read_text()
    outline = re.search(r'O: `([^`]+)`', source).group(1)
    for mode, ink, page in [('base', '#181818', '#FFFFFF'), ('dark', '#F3F3F3', '#181818')]:
        output = root / mode / 'media'
        output.mkdir(parents=True, exist_ok=True)
        if name in ('Play', 'Pause'):
            solid = re.search(r'F: `([^`]+)`', source).group(1)
            (output / ('ic_' + name.lower() + '_solid.svg')).write_text(
                '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24">'
                + solid.replace('currentColor', '#FFFFFF') + '</svg>\n')
        for variant, color in [('', ink), ('_inverse', '#FFFFFF')] if name in ('Microphone', 'ChevronDown') else [('', ink)]:
            (output / ('ic_' + name.lower() + variant + '.svg')).write_text(
                '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none">'
                + outline.replace('currentColor', color) + '</svg>\n')

# Use the same monochrome marks as src/logos.ts for presets and magpie.
for name in ('openai', 'gemini', 'claude', 'deepseek', 'magpie', 'ling', 'qwen', 'zhipu', 'groq', 'siliconcloud', 'mistral', 'elevenlabs'):
    source = pathlib.Path('node_modules/@lobehub/icons-static-svg/icons', name + '.svg').read_text()
    source = re.sub(r'<title>.*?</title>| style="[^"]*"', '', source).replace('"1em"', '"18"')
    for mode, ink in [('base', '#181818'), ('dark', '#F3F3F3')]:
        target = root / mode / 'media' / ('brand_' + name + '.svg')
        target.write_text(source.replace('currentColor', ink))
