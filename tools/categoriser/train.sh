#!/bin/sh
# Trains the model and puts it in the backend: sh train.sh DIR FASTTEXT (see README.md)
set -e
cd "$(dirname "$0")"
dir=$1 fasttext=$2
python prepare.py "$dir"
"$fasttext" supervised -input "$dir/train.txt" -output "$dir/model" -dim 16 -minn 2 -maxn 5 -wordNgrams 2 -minCount 5 \
	-bucket 1000000 -epoch 5 -lr 0.3 -loss softmax -verbose 0
"$fasttext" quantize -input "$dir/train.txt" -output "$dir/model" -qnorm -cutoff 100000 -retrain -epoch 1 -lr 0.1 -verbose 0
"$fasttext" test "$dir/model.ftz" "$dir/holdout.txt"
cp "$dir/model.ftz" ../../backend/internal/categorise/model.ftz
