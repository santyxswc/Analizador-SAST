{{-- A partial: label comes from the view that includes it. --}}
<span class="{{ $style }}">{!! $label !!}</span> {{-- expect: php/reflected-xss --}}
<span class="{!! $style !!}">{{ $label }}</span>
